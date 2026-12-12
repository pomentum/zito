// Makes the cryptography bill of materials of zito: a CycloneDX 1.6 JSON of the cryptography the code calls (ADR-0004). The file is
// made, never kept in git: CI makes it for each run and keeps it as an artifact (workflows/assurance.yml), and the checks make it too.
//
//   node tools/cbom.mjs [--out <file>] [--version <version>]
//
// It finds each `crypto` package the code of `src/` imports and describes it from the table below. It fails when the code imports a
// `crypto` package the table does not describe, and when the table describes one the code no longer imports, so the file cannot go
// stale. A new `crypto` import adds its row to the table in the same change. `--out` defaults to .dev/cbom/zito.cdx.json; `--version`
// defaults to the nearest tag of git, or 0.0.0-unreleased. The time is SOURCE_DATE_EPOCH when it is set, so a build can be made again.
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const run = (cmd, args) => execFileSync(cmd, args, { cwd: root, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"], env: { ...process.env, CGO_ENABLED: "0" } }).trim();

/** What each `crypto` package is used for. One row for each package the code imports, and no other. */
const ASSETS = {
  "crypto/md5": {
    ref: "crypto-md5",
    name: "MD5",
    description:
      "The Soulseek login message carries the MD5 sum of the user name and the password joined, and a sum of the password alone is read and not checked. The protocol asks for it: it is not a choice of zito, and it protects nothing against an attacker who can read the connection.",
    primitive: "hash",
    functions: ["digest"],
    oid: "1.2.840.113549.2.5",
    purpose: "the login message's sum (the protocol's own)",
  },
  "crypto/rand": {
    ref: "crypto-rand",
    name: "Go crypto/rand",
    description:
      "The operating system's random generator. It makes the 4-byte token of a request that asks the server to have a peer connect, so that another user cannot guess the token and give an answer in its place.",
    primitive: "drbg",
    functions: ["generate"],
    purpose: "the token of an indirect connection",
  },
};

const args = process.argv.slice(2);
const flag = (name, fallback) => {
  const i = args.indexOf(name);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const out = flag("--out", join(root, ".dev", "cbom", "zito.cdx.json"));

let version = flag("--version", "");
if (!version) {
  try {
    version = run("git", ["describe", "--tags", "--abbrev=0"]).replace(/^v/, "");
  } catch {
    version = "0.0.0-unreleased";
  }
}

// the `crypto` imports of each non-test Go file under src/, read from the import section of the file
const imported = new Map(); // package -> the files that import it
const folders = run("go", ["list", "-f", "{{.Dir}}|{{join .GoFiles \",\"}}", "./src/..."]).split("\n").filter(Boolean);
for (const line of folders) {
  const [dir, files] = line.split("|");
  for (const file of files.split(",").filter(Boolean)) {
    const path = join(dir, file);
    const text = readFileSync(path, "utf8");
    const head = text.split(/\n(?:func|type|var|const) /)[0];
    for (const m of head.matchAll(/^\s*(?:[\w.]+\s+)?"(crypto(?:\/[\w/]+)?)"/gm)) {
      if (!imported.has(m[1])) imported.set(m[1], new Set());
      imported.get(m[1]).add(relative(root, path).split("\\").join("/"));
    }
  }
}

const problems = [];
for (const pkg of imported.keys()) if (!ASSETS[pkg]) problems.push(`the code imports ${pkg} and tools/cbom.mjs does not describe it: add a row to ASSETS`);
for (const pkg of Object.keys(ASSETS)) if (!imported.has(pkg)) problems.push(`tools/cbom.mjs describes ${pkg} and the code of src/ does not import it: remove its row`);
if (problems.length) {
  for (const p of problems) console.error(`cbom: ${p}`);
  process.exit(1);
}

const module = run("go", ["list", "-m"]);
const mainRef = `pkg:golang/${module}@${version}`;
const components = [...imported.keys()].sort().map((pkg) => {
  const a = ASSETS[pkg];
  const props = { primitive: a.primitive, cryptoFunctions: a.functions, implementationPlatform: "generic" };
  return {
    type: "cryptographic-asset",
    "bom-ref": a.ref,
    name: a.name,
    description: a.description,
    cryptoProperties: { assetType: "algorithm", algorithmProperties: props, ...(a.oid ? { oid: a.oid } : {}) },
    evidence: { occurrences: [...imported.get(pkg)].sort().map((location) => ({ location })) },
    properties: [
      { name: "zito:import", value: pkg },
      { name: "zito:purpose", value: a.purpose },
    ],
  };
});

const now = process.env.SOURCE_DATE_EPOCH ? new Date(Number(process.env.SOURCE_DATE_EPOCH) * 1000) : new Date();
const bom = {
  bomFormat: "CycloneDX",
  specVersion: "1.6",
  serialNumber: "urn:uuid:" + uuidFrom(`${module}@${version}:${components.map((c) => c["bom-ref"] + c.evidence.occurrences.map((o) => o.location)).join(",")}`),
  version: 1,
  metadata: {
    timestamp: now.toISOString(),
    tools: { components: [{ type: "application", name: "tools/cbom.mjs", description: "zito's own CBOM maker, over the imports of src/" }] },
    component: {
      type: "library",
      "bom-ref": mainRef,
      name: module,
      version,
      description: "A lightweight Go client library for the Soulseek peer-to-peer protocol",
      purl: mainRef,
      licenses: [{ license: { id: "MIT" } }],
      supplier: { name: "Pomentum", url: ["https://pomentum.dev"] },
    },
    properties: [
      { name: "zito:scope", value: "zito's own calls to Go's crypto packages, one entry for each. It lists no algorithm of a program that uses zito." },
      {
        name: "zito:transport",
        value:
          "none. The Soulseek protocol is not encrypted: zito opens plain TCP connections to the server and to peers, and uses no TLS. What is sent, a login and searches included, can be read on the way.",
      },
      { name: "zito:not-cryptography", value: "compress/zlib compresses the answer to a search. It is not a cryptographic call and is not listed." },
    ],
  },
  components,
};

mkdirSync(dirname(out), { recursive: true });
writeFileSync(out, JSON.stringify(bom, null, 2) + "\n");
console.log(`cbom: ${out} (${components.length} cryptographic assets)`);

/** A version 5-style UUID from a text, so the same inputs give the same serial number. */
function uuidFrom(text) {
  const h = createHash("sha256").update(text).digest("hex");
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-5${h.slice(13, 16)}-a${h.slice(17, 20)}-${h.slice(20, 32)}`;
}
