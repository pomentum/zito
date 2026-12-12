#!/usr/bin/env node
// Runs the opt-in tests of the real Soulseek network, one after another, with the owner's accounts, and says what each did.
//
//   node tools/real-network.mjs                       the three tests, asking for the accounts
//   node tools/real-network.mjs --only social,peer    some of them: social, share, obfuscated, peer, keep, talk, reach, wishlist
//   node tools/real-network.mjs --mapport             ask the router to forward the listen ports (UPnP) for the peer test
//   node tools/real-network.mjs --mapport --gateway 192.168.1.1   and NAT-PMP at that router
//   node tools/real-network.mjs --pause 120           seconds between two tests, 60 when not given
//   node tools/real-network.mjs --dry-run             say what would run, and run nothing
//
// The accounts are read from ZITO_TEST_SOULSEEK_USER, _PASSWORD, _USER2 and _PASSWORD2 when they are set, and asked for otherwise (a
// password is not echoed). They go to the test process through its environment and nowhere else: not to a file, not to the command line, and
// every line of output has them replaced by *** before it is shown or kept. The output is kept in .dev/real-network/ (git ignores it).
// It makes no account. Close every other client of the accounts first: the server keeps one login for each.
import { spawn, spawnSync } from "node:child_process";
import { mkdirSync, createWriteStream } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");

const TESTS = {
  social: { name: "TestReadingRequestsOnTheRealSoulseekNetwork", flag: "ZITO_TEST_SOULSEEK_SOCIAL", needs: 1, timeout: "3m", what: "reading requests: rooms, status, interests, privileges" },
  share: { name: "TestSharingOnTheRealSoulseekNetwork", flag: "ZITO_TEST_SOULSEEK_SHARE", needs: 1, timeout: "5m", what: "sharing: joins the distributed network, 90 s" },
  obfuscated: { name: "TestObfuscatedConnectionsOnTheRealSoulseekNetwork", flag: "ZITO_TEST_SOULSEEK_OBFUSCATED", needs: 1, timeout: "6m", what: "obfuscation: one search, then user info from peers that announce an obfuscated port" },
  reach: { name: "TestReachabilityOnTheRealSoulseekNetwork", flag: "ZITO_TEST_SOULSEEK_REACH", needs: 1, timeout: "10m", what: "the router, children and the obfuscated port: asks the router to forward the port, then waits 5 minutes" },
  wishlist: { name: "TestWishlistOnTheRealSoulseekNetwork", flag: "ZITO_TEST_SOULSEEK_WISHLIST", needs: 2, timeout: "22m", what: "two accounts: a wishlist search, which the server runs once in its interval (about 15 minutes)" },
  keep: { name: "TestKeepOnTheRealSoulseekNetwork", flag: "ZITO_TEST_SOULSEEK_KEEP", needs: 1, timeout: "5m", what: "keep-alive and Keep: pings for 20 s, then the connection is cut and Keep logs in again" },
  talk: { name: "TestTwoAccountsTalkOnTheRealSoulseekNetwork", flag: "ZITO_TEST_SOULSEEK_TALK", needs: 2, timeout: "9m", what: "two accounts: messages, a room, interests, searches of a user and a room, status, keep-alive" },
  peer: { name: "TestPeersOnTheRealSoulseekNetwork", flag: "ZITO_TEST_SOULSEEK_PEER", needs: 2, timeout: "6m", what: "two accounts: search, browse, user info, folder, download" },
};

// redactor makes a function that replaces each secret in a line. A longer secret goes first, so that one that holds another is whole.
export function redactor(secrets) {
  const list = [...new Set(secrets.filter((s) => s && s.length >= 3))].sort((a, b) => b.length - a.length);
  return (line) => list.reduce((l, s) => l.split(s).join("***"), line);
}

function ask(label, hidden) {
  return new Promise((resolve) => {
    if (!process.stdin.isTTY) {
      console.error(`${label}: there is no terminal to ask in. Set the ZITO_TEST_SOULSEEK_* variables.`);
      process.exit(2);
    }
    process.stdout.write(`${label}: `);
    let text = "";
    process.stdin.setRawMode(true);
    process.stdin.setEncoding("utf8");
    process.stdin.resume();
    const onData = (chunk) => {
      for (const ch of chunk) {
        if (ch === "\r" || ch === "\n") {
          process.stdin.setRawMode(false);
          process.stdin.pause();
          process.stdin.off("data", onData);
          process.stdout.write("\n");
          return resolve(text);
        }
        if (ch === "\u0003") {
          process.stdin.setRawMode(false);
          process.stdout.write("\n");
          process.exit(130);
        }
        if (ch === "\u007f" || ch === "\b") {
          text = text.slice(0, -1);
        } else if (ch >= " ") {
          text += ch;
          if (!hidden) process.stdout.write(ch);
        }
      }
    };
    process.stdin.on("data", onData);
  });
}

function parse(argv) {
  const o = { only: Object.keys(TESTS), mapport: false, gateway: "", dry: false, pause: 60 };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === "--only") o.only = (argv[++i] ?? "").split(",").filter(Boolean);
    else if (a === "--mapport") o.mapport = true;
    else if (a === "--gateway") o.gateway = argv[++i] ?? "";
    else if (a === "--pause") o.pause = Number(argv[++i]);
    else if (a === "--dry-run") o.dry = true;
    else {
      console.error(`unknown argument ${a}`);
      process.exit(2);
    }
  }
  for (const n of o.only) if (!TESTS[n]) {
    console.error(`unknown test ${n}: one of ${Object.keys(TESTS).join(", ")}`);
    process.exit(2);
  }
  if (!Number.isFinite(o.pause) || o.pause < 0 || o.pause > 3600) {
    console.error("--pause takes a number of seconds, up to 3600");
    process.exit(2);
  }
  if (o.gateway && !/^[0-9a-fA-F:.]+$/.test(o.gateway)) {
    console.error("--gateway takes the router's address, such as 192.168.1.1");
    process.exit(2);
  }
  return o;
}

// The tests are built once, to a path that stays the same from one run to the next. `go test` builds each run into a new temporary folder, and
// Windows Defender Firewall asks again, for each new program that listens, whether to let it through; a program at a path it has been told about
// is not asked about again.
function build(env) {
  const exe = join(root, ".dev", "real-network", process.platform === "win32" ? "zito-real.test.exe" : "zito-real.test");
  mkdirSync(dirname(exe), { recursive: true });
  const r = spawnSync("go", ["test", "-c", "-o", exe, "./tests"], { cwd: root, env, encoding: "utf8" });
  if (r.status !== 0) {
    console.error("The tests did not build:");
    console.error(r.stdout + r.stderr);
    process.exit(2);
  }
  return exe;
}

function run(test, exe, env, redact, log) {
  return new Promise((resolve) => {
    const args = ["-test.run", "^" + test.name + "$", "-test.v", "-test.count=1", "-test.timeout", test.timeout];
    const child = spawn(exe, args, { cwd: join(root, "tests"), env, stdio: ["ignore", "pipe", "pipe"] });
    let status = "UNKNOWN";
    let pending = "";
    const out = (data) => {
      pending += data.toString();
      const lines = pending.split("\n");
      pending = lines.pop();
      for (const l of lines) {
        const line = redact(l.replace(/\r$/, ""));
        const m = /^--- (PASS|FAIL|SKIP): /.exec(line);
        if (m) status = m[1];
        console.log(line);
        log.write(line + "\n");
      }
    };
    child.stdout.on("data", out);
    child.stderr.on("data", out);
    child.on("error", (e) => {
      console.error(`the tests could not start: ${e.message}`);
      resolve("ERROR");
    });
    child.on("close", () => {
      if (pending) out("\n");
      resolve(status);
    });
  });
}

async function main() {
  const o = parse(process.argv.slice(2));
  const needed = Math.max(...o.only.map((n) => TESTS[n].needs));
  if (o.dry) {
    for (const n of o.only) console.log(`would run ${TESTS[n].name} (${TESTS[n].what}), timeout ${TESTS[n].timeout}`);
    console.log(`accounts needed: ${needed}. Router ports: ${o.mapport ? "asked to be forwarded" + (o.gateway ? ` (NAT-PMP at ${o.gateway})` : " (UPnP)") : "left alone"}.`);
    return;
  }
  const env = { ...process.env, CGO_ENABLED: "0" };
  const get = async (key, label, hidden) => {
    if (!env[key]) env[key] = await ask(label, hidden);
    return env[key];
  };
  console.log("Close every other Soulseek client that uses these accounts first: the server keeps one login for each.");
  await get("ZITO_TEST_SOULSEEK_USER", "first account", false);
  await get("ZITO_TEST_SOULSEEK_PASSWORD", "first password", true);
  let only = o.only;
  if (needed >= 2) {
    await get("ZITO_TEST_SOULSEEK_USER2", "second account (empty to skip the two-account test)", false);
    if (env.ZITO_TEST_SOULSEEK_USER2) await get("ZITO_TEST_SOULSEEK_PASSWORD2", "second password", true);
    else {
      only = only.filter((n) => TESTS[n].needs < 2);
      console.log("No second account: the two-account test is skipped.");
    }
  }
  if (!env.ZITO_TEST_SOULSEEK_USER || !env.ZITO_TEST_SOULSEEK_PASSWORD) {
    console.error("The first account and its password are needed.");
    process.exit(2);
  }
  if (o.mapport) {
    env.ZITO_TEST_SOULSEEK_MAPPORT = "1";
    if (o.gateway) env.ZITO_TEST_SOULSEEK_GATEWAY = o.gateway;
    console.log("The peer test will ask the router to forward ports 2234 and 2235, and remove them when it ends.");
  }
  const redact = redactor([env.ZITO_TEST_SOULSEEK_PASSWORD, env.ZITO_TEST_SOULSEEK_PASSWORD2]);

  const dir = join(root, ".dev", "real-network");
  mkdirSync(dir, { recursive: true });
  const file = join(dir, `${new Date().toISOString().replace(/[:.]/g, "-")}.log`);
  const log = createWriteStream(file);
  const exe = build(env);
  console.log("The tests are built to " + exe + ". If Windows asks whether to let it through, say yes for private networks: the first time only.");
  const results = [];
  for (const [i, n] of only.entries()) {
    const t = TESTS[n];
    // the server seems to ignore a login that comes soon after another from the same address, so the tests are spaced
    if (i > 0) {
      console.log(`
Waiting ${o.pause} s before the next login.`);
      await new Promise((r) => setTimeout(r, o.pause * 1000));
    }
    console.log(`\n=== ${n}: ${t.what}`);
    const e = { ...env, [t.flag]: "1" };
    if (t.needs < 2) {
      // a test of one account must not log in a second one: the sharing test would do it when it is given the account
      delete e.ZITO_TEST_SOULSEEK_USER2;
      delete e.ZITO_TEST_SOULSEEK_PASSWORD2;
    }
    results.push([n, await run(t, exe, e, redact, log)]);
  }
  log.end();
  console.log("\nResult");
  for (const [n, s] of results) console.log(`  ${s.padEnd(5)} ${n}`);
  console.log(`The output, without the passwords, is in ${file}`);
  if (results.some(([, s]) => s !== "PASS")) process.exit(1);
}

if (process.argv[1] && import.meta.url.endsWith(process.argv[1].replace(/\\/g, "/").split("/").pop())) await main();
