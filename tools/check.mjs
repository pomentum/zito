// The repository's checks, the one list of them: `node tools/check.mjs` runs this, on a workstation and in CI alike
// (.github/workflows/ci.yml). CI adds nothing of its own.
//   node tools/check.mjs
// First the hygiene rules, the records and the project's FIRST steps (tools/project-checks.mjs) side by side; when they all pass,
// the project's THEN steps, as many at a time as the machine's cores allow. Each step's output goes to .dev/check/<step>.log (git
// ignores .dev); in GitHub Actions it is also folded into a group of the job's log, and a failed step is an error annotation. A failed
// step's last lines are printed at the end. Exits 0 only when every step passed.
import { spawn } from "node:child_process";
import { mkdirSync, writeFileSync } from "node:fs";
import { availableParallelism } from "node:os";
import { join } from "node:path";
import { FIRST, THEN } from "./project-checks.mjs";
import { ROOT } from "./lib/lib.mjs";

const node = (name, ...args) => ({ name, program: process.execPath, args: [join(ROOT, "tools", ...args[0].split("/")), ...args.slice(1)], shell: false });

/** The checks every repository has; the project adds its own in project-checks.mjs. */
const BUILT_IN = [
  node("hygiene", "hygiene.mjs"),
  node("core", "core.mjs", "check"),
  node("licence", "licence.mjs", "check"),
  node("records", "records.mjs", "check"),
  node("prose (advisory)", "records.mjs", "lint"),
];

const projectStep = ({ name, command, cwd = ".", env = {} }) => ({
  name,
  program: command,
  args: [],
  shell: true,
  cwd: join(ROOT, cwd),
  env,
});

const LOGS = join(ROOT, ".dev", "check");
const github = process.env.GITHUB_ACTIONS === "true";
const atOnce = Math.max(2, Math.floor(availableParallelism() / 3));
const seconds = (ms) => `${Math.round(ms / 1000)} s`;

/** Runs one step, its output kept whole; settles with whether it passed and how long it took. */
function runStep({ name, program, args, shell, cwd = ROOT, env = {} }) {
  const started = Date.now();
  return new Promise((resolve) => {
    const chunks = [];
    const child = spawn(program, args, {
      cwd,
      shell,
      env: { ...process.env, ...env, FORCE_COLOR: "0", NO_COLOR: "1" },
      stdio: ["ignore", "pipe", "pipe"],
    });
    child.stdout.on("data", (chunk) => chunks.push(chunk));
    child.stderr.on("data", (chunk) => chunks.push(chunk));
    const done = (code) => {
      const output = Buffer.concat(chunks).toString("utf8").replace(/\u001b\[[0-9;]*m/g, "");
      const file = join(LOGS, `${name.replace(/[^a-z0-9-]+/gi, "-")}.log`);
      writeFileSync(file, output);
      const passed = code === 0;
      const line = `${passed ? "ok  " : "FAIL"}  ${name.padEnd(24)} ${seconds(Date.now() - started).padStart(6)}`;
      if (github) {
        console.log(`::group::${line}`);
        console.log(output);
        console.log("::endgroup::");
        if (!passed) console.log(`::error title=${name}::${name} failed: its log is in the group above`);
      } else console.log(`  ${line}`);
      // a step's `note:` lines are shown even when it passes: what it did not check must not hide in a log
      for (const note of output.split("\n").filter((text) => text.startsWith("note: "))) {
        console.log(github ? `::notice title=${name}::${note.slice(6).trim()}` : `        ${note.trim()}`);
      }
      resolve({ name, passed, output, file });
    };
    child.on("error", () => done(1));
    child.on("close", (code) => done(code ?? 1));
  });
}

/** Runs the steps, at most `limit` at a time, in their order; settles with every result. */
async function runAll(steps, limit) {
  const results = [];
  let next = 0;
  const lane = async () => {
    while (next < steps.length) results.push(await runStep(steps[next++]));
  };
  await Promise.all(Array.from({ length: Math.min(limit, steps.length) }, lane));
  return results;
}

const started = Date.now();
mkdirSync(LOGS, { recursive: true });
console.log(`checking: ${atOnce} steps at a time; output in .dev/check/`);
const first = [...BUILT_IN, ...FIRST.map(projectStep)];
const firstResults = await runAll(first, first.length);
// the later steps import what the first built: none runs over a failure
const results = firstResults.every((result) => result.passed) ? [...firstResults, ...(await runAll(THEN.map(projectStep), atOnce))] : firstResults;
const failed = results.filter((result) => !result.passed);
if (!github) {
  for (const { name, output, file } of failed) {
    console.log(`\n--- ${name} (${file}), its last lines ---`);
    console.log(output.split("\n").slice(-40).join("\n"));
  }
}
console.log(`\n${failed.length === 0 ? "passed" : `${failed.length} failed`} in ${seconds(Date.now() - started)}`);
process.exit(failed.length === 0 ? 0 : 1);
