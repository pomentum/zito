// Makes the software bill of materials of zito: a CycloneDX 1.6 JSON of what the module is made of (ADR-0004). It reads `go list`, so it
// lists the Go modules the build uses (none while zito imports only the standard library) and the standard-library packages the three
// public packages use, imported by them or by what they import, with the Go release that provides them. It reads no network and writes one file.
//
//   node tools/sbom.mjs [--out <file>] [--version <version>]
//
// `--out` defaults to .dev/sbom/zito.cdx.json. `--version` defaults to the nearest tag of git, or 0.0.0-unreleased. The time is
// SOURCE_DATE_EPOCH when it is set, so a build can be made again byte for byte.
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const run = (cmd, args) => execFileSync(cmd, args, { cwd: root, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"], env: { ...process.env, CGO_ENABLED: "0" } }).trim();

const args = process.argv.slice(2);
const flag = (name, fallback) => {
  const i = args.indexOf(name);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const out = flag("--out", join(root, ".dev", "sbom", "zito.cdx.json"));

let version = flag("--version", "");
if (!version) {
  try {
    version = run("git", ["describe", "--tags", "--abbrev=0"]).replace(/^v/, "");
  } catch {
    version = "0.0.0-unreleased";
  }
}

const module = run("go", ["list", "-m"]);
const goVersion = run("go", ["env", "GOVERSION"]).replace(/^go/, "");
const modules = run("go", ["list", "-m", "-json", "all"])
  .split(/(?<=\})\s*(?=\{)/)
  .filter(Boolean)
  .map((text) => JSON.parse(text))
  .filter((m) => !m.Main);
const packages = run("go", ["list", "-deps", "-f", "{{if .Standard}}{{.ImportPath}}{{end}}", ".", "./proto", "./share"])
  .split("\n")
  .filter(Boolean)
  .sort();

const purl = (path, v) => `pkg:golang/${path}@${v}`;
const stdlibRef = `pkg:golang/stdlib@${goVersion}`;
const components = [
  {
    type: "library",
    "bom-ref": stdlibRef,
    name: "stdlib",
    group: "golang",
    version: goVersion,
    description: "The Go standard library, from the Go release that builds zito. The packages the build uses, zito's imports and theirs, are listed as properties.",
    purl: stdlibRef,
    licenses: [{ license: { id: "BSD-3-Clause" } }],
    properties: packages.map((value) => ({ name: "go:package", value })),
  },
  ...modules.map((m) => ({
    type: "library",
    "bom-ref": purl(m.Path, m.Version),
    name: m.Path,
    version: m.Version,
    purl: purl(m.Path, m.Version),
  })),
];

const mainRef = purl(module, version);
const now = process.env.SOURCE_DATE_EPOCH ? new Date(Number(process.env.SOURCE_DATE_EPOCH) * 1000) : new Date();
const bom = {
  bomFormat: "CycloneDX",
  specVersion: "1.6",
  serialNumber: "urn:uuid:" + uuidFrom(`${module}@${version}:${goVersion}:${modules.map((m) => m.Path + m.Version).join(",")}`),
  version: 1,
  metadata: {
    timestamp: now.toISOString(),
    tools: { components: [{ type: "application", name: "tools/sbom.mjs", description: "zito's own SBOM maker, over go list" }] },
    component: {
      type: "library",
      "bom-ref": mainRef,
      name: module,
      version,
      description: "A lightweight Go client library for the Soulseek peer-to-peer protocol",
      purl: mainRef,
      licenses: [{ license: { id: "MIT" } }],
      supplier: { name: "Pomentum", url: ["https://pomentum.dev"] },
      externalReferences: [{ type: "vcs", url: "https://github.com/pomentum/zito" }],
    },
  },
  components,
  dependencies: [
    { ref: mainRef, dependsOn: components.map((c) => c["bom-ref"]) },
    ...components.map((c) => ({ ref: c["bom-ref"], dependsOn: [] })),
  ],
};

mkdirSync(dirname(out), { recursive: true });
writeFileSync(out, JSON.stringify(bom, null, 2) + "\n");
console.log(`sbom: ${out} (${modules.length} modules, ${packages.length} standard-library packages)`);

/** A version 5-style UUID from a text, so the same inputs give the same serial number. */
function uuidFrom(text) {
  const h = createHash("sha256").update(text).digest("hex");
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-5${h.slice(13, 16)}-a${h.slice(17, 20)}-${h.slice(20, 32)}`;
}
