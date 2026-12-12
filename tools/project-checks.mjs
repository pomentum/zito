// The project's own checks: where the stack's format, type, test and build steps go. tools/check.mjs runs them beside the
// hygiene rules and the records, and CI runs the same list (docs/guide/rules.md, Checks). A check lives here or it does
// not exist: never add one only to CI.
//
// A step is { name, command, cwd?, env? }. `command` is a shell command line, run from the repository's root or from `cwd` (a path
// from the root). A step passes when it exits 0. Its output goes to .dev/check/<name>.log.
//
// FIRST runs before the rest, side by side, and stops the run when any step fails: what the other steps need (the format as
// committed, the type check or build their suites import). THEN runs after, as many at a time as the machine's cores allow, so put
// the slowest first.
//
import { spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

// Examples, to copy once the stack is chosen (ADR-0001):
//   Node:    { name: "format", command: "npx prettier --check ." }, { name: "types", command: "npx tsc -b" }, { name: "tests", command: "npm test" }
//   Python:  { name: "lint", command: "ruff check . && ruff format --check ." }, { name: "types", command: "mypy" }, { name: "tests", command: "pytest" }
//   Go:      { name: "format", command: 'test -z "$(gofmt -l .)"' }, { name: "vet", command: "go vet ./..." }, { name: "tests", command: "go test ./..." }
//   Rust:    { name: "format", command: "cargo fmt --check" }, { name: "clippy", command: "cargo clippy -- -D warnings" }, { name: "tests", command: "cargo test" }

/**
 * Which files are tests, as a pattern on their path from the root. tools/records.mjs reads them for the requirements they name
 * (`FEAT-0012 R3`). Widen it where tests sit beside the code, for example /(^|\/)tests\/|_test\.go$/.
 */
export const TEST_FILES = /(^|\/)tests\/|_test\.go$/;

/** Before the rest; a failure stops the run. */
export const FIRST = [
  // the format, as `gofmt` prints a file that is not formatted
  {
    name: "format",
    command:
      "node -e \"const o=require('node:child_process').execFileSync('gofmt',['-l','.']).toString().trim();if(o){console.error(o);process.exit(1)}\"",
  },
];

/**
 * After FIRST, side by side, the slowest first. In the template itself (init.mjs is still there) the first step is the tests of the
 * tools; they are not copied to a repository made from it, which adds its own.
 */
// Secrets in the git history are gitleaks' (.gitleaks.toml). CI installs the pinned release first. A workstation without it skips the step,
// and the step's name says so; in CI a missing gitleaks fails.
const GITLEAKS =
  process.env.CI || spawnSync("gitleaks", ["version"]).status === 0
    ? { name: "gitleaks", command: "gitleaks git --config .gitleaks.toml --redact --no-banner --verbose ." }
    : { name: "gitleaks skipped, not installed", command: "node --version" };

const GO = { CGO_ENABLED: "0" }; // the library is pure Go: no cgo, so it builds the same on every system
const GO_STEPS = [
  GITLEAKS,
  // the SBOM can be made: tools/sbom.mjs reads go list and writes CycloneDX (ADR-0004); CI keeps the file (workflows/assurance.yml)
  { name: "sbom", command: "node tools/sbom.mjs --out .dev/sbom/zito.cdx.json" },
  // the CBOM can be made, and it names every crypto package the code imports and no other: tools/cbom.mjs fails otherwise (ADR-0004)
  { name: "cbom", command: "node tools/cbom.mjs --out .dev/cbom/zito.cdx.json" },
  { name: "tests", command: "go test ./...", env: GO },
  { name: "vet", command: "go vet ./...", env: GO },
  // the library type-checks for the three systems it is used on (vet compiles it)
  { name: "check linux", command: "go vet ./...", env: { ...GO, GOOS: "linux" } },
  { name: "check macos", command: "go vet ./...", env: { ...GO, GOOS: "darwin" } },
  { name: "check windows", command: "go vet ./...", env: { ...GO, GOOS: "windows" } },
];
export const THEN = existsSync(join(dirname(fileURLToPath(import.meta.url)), "init.mjs"))
  ? [{ name: "tests of the tools", command: "node --test tests/*.test.mjs" }, ...GO_STEPS] // a glob: Node 24 runs a folder argument as a module
  : GO_STEPS;
