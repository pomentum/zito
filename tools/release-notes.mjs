// The notes of one release: the section of CHANGELOG.md that has the version's heading (`## 0.1.0`, `## 0.1.0 - 2026-12-12` or
// `## [0.1.0]`), up to the next `## ` heading. release.yml puts them on the GitHub release (ADR-0007).
//
//   node tools/release-notes.mjs --version 0.1.0 [--changelog CHANGELOG.md] [--out notes.md]
//
// It fails when the version is not MAJOR.MINOR.PATCH, when the changelog has no section of it or two, and when the section is empty. With no
// --out it prints the notes.
import { readFileSync, writeFileSync } from "node:fs";

function fail(message) {
  console.error(`release-notes: ${message}`);
  process.exit(1);
}

const args = process.argv.slice(2);
const opt = (name, fallback) => {
  const i = args.indexOf(name);
  return i >= 0 && i + 1 < args.length ? args[i + 1] : fallback;
};
const version = opt("--version");
const parts = (version ?? "").split(".");
if (parts.length !== 3 || !parts.every((p) => p.length > 0 && [...p].every((c) => c >= "0" && c <= "9"))) {
  fail("give --version MAJOR.MINOR.PATCH, such as 0.1.0");
}

const CR = String.fromCharCode(13);
const lines = readFileSync(opt("--changelog", "CHANGELOG.md"), "utf8").split("\n").map((l) => l.split(CR).join(""));

// the version a heading names: `## 0.1.0`, `## 0.1.0 - date` or `## [0.1.0]`
function named(line) {
  if (!line.startsWith("## ")) return "";
  let rest = line.slice(3).trim();
  if (rest.startsWith("[")) rest = rest.slice(1);
  const stop = [...rest].findIndex((c) => c === " " || c === "]");
  return stop < 0 ? rest : rest.slice(0, stop);
}

const starts = lines.flatMap((l, i) => (named(l) === version ? [i] : []));
if (starts.length === 0) fail(`CHANGELOG.md has no section "## ${version}": move the Unreleased entries under it in the release commit`);
if (starts.length > 1) fail(`CHANGELOG.md has ${starts.length} sections of ${version}`);

let end = lines.findIndex((l, i) => i > starts[0] && l.startsWith("## "));
if (end < 0) end = lines.length;
const body = lines.slice(starts[0] + 1, end);
// a section holds something when a line is not blank and not only a "###" heading
if (!body.some((l) => l.trim() !== "" && !l.startsWith("#"))) fail(`the section of ${version} in CHANGELOG.md is empty`);

const notes = body.join("\n").trim() + "\n";
const out = opt("--out");
if (out) writeFileSync(out, notes);
else process.stdout.write(notes);
