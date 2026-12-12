// The core: the files a repository inherits from the template (the guides, the record templates and the tools), and how
// a repository keeps them. A core file is identical in every repository and is never edited there: a repository departs from a rule
// only through docs/guide/overrides.md, backed by an accepted ADR.
//   node tools/core.mjs manifest [--write]        template side: the core files with their hashes, in .template-core.json
//   node tools/core.mjs check                      every repository: core files unedited, overrides valid, active overrides listed
//   node tools/core.mjs status --from <template>   what the template changed since this repository last synced
//   node tools/core.mjs sync --from <template> [--apply] [--overwrite]
//                                                  copy what is outdated, new or missing (a dry run without --apply). --overwrite also
//                                                  replaces an edited core file: its edit belonged in overrides.md.
// <template> is a folder: a clone or the working tree of the template. The installed manifest is this repository's
// .template-core.json, copied by `init` and moved forward by `sync`.
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { loadRecords } from "./records.mjs";
import { isAccepted, parseOverrides } from "./lib/overrides.mjs";
import { ROOT, commitOf, repoFiles, report } from "./lib/lib.mjs";

export const MANIFEST = ".template-core.json";

/** Core files named one by one: the guides every repository inherits, and the templates of its records. */
const EXACT = [
  "docs/guide/rules.md",
  "docs/guide/git.md",
  "docs/guide/writing.md",
  "docs/guide/DEVELOPMENT.template.md",
  "docs/adrs/template.md",
  "docs/features/template.md",
  "docs/bugs/template.md",
  "docs/research/template.md",
  "docs/trials/template.md",
];
/**
 * Core folders: the tools. Their tests stay in the template: they copy the files of the repository they run in, so they only hold in
 * one whose files are the template's.
 */
const PREFIXES = ["tools/"];
/** Not core: the template's own, or the repository's own. */
const EXCLUDE = ["tools/init.mjs", "tools/project-checks.mjs"];
/** Template-only folders: the licence texts `init` can install. */
const EXCLUDE_FOLDERS = ["tools/licences/"];
/** A placeholder `init` fills. A core file holds none, or it would differ in every repository (the tools and tests only mention them). */
const PLACEHOLDER = /\{\{(name|description|holder|remote|contact|owners|year|date)\}\}/;
/** A rule's id at the start of its bullet: `**[git.no-rebase]`. */
const RULE_ID = /\*\*\[([a-z][a-z0-9]*(?:\.[a-z0-9-]+)+)\]/g;

/** The core files a template holds: the exact list and the core folders, less what is not core. */
export function coreFiles(root = ROOT) {
  const files = repoFiles(root);
  return files
    .filter((file) => EXACT.includes(file) || (PREFIXES.some((prefix) => file.startsWith(prefix)) && !EXCLUDE.includes(file) && !EXCLUDE_FOLDERS.some((folder) => file.startsWith(folder))))
    .sort();
}

/** The hash of a file's text, with line endings made LF so a checkout on any system agrees; undefined when the file is absent. */
export function hashOf(root, file) {
  const path = join(root, file);
  if (!existsSync(path)) return undefined;
  const text = readFileSync(path, "utf8").replace(/\r\n/g, "\n");
  return createHash("sha256").update(text).digest("hex");
}

/** A short version of a set of hashes: changes when any core file does. */
export function versionOf(files) {
  const lines = Object.entries(files).sort(([a], [b]) => a.localeCompare(b)).map(([file, hash]) => `${file} ${hash}`);
  return createHash("sha256").update(lines.join("\n")).digest("hex").slice(0, 12);
}

export function readManifest(root = ROOT) {
  const path = join(root, MANIFEST);
  return existsSync(path) ? JSON.parse(readFileSync(path, "utf8")) : undefined;
}

/** The manifest a template makes from its working tree, and the problems that stop it (a placeholder in a core file). */
export function buildManifest(root = ROOT) {
  const files = {};
  const problems = [];
  for (const file of coreFiles(root)) {
    files[file] = hashOf(root, file);
    if (!/^(tools|tests)\//.test(file) && PLACEHOLDER.test(readFileSync(join(root, file), "utf8"))) {
      problems.push(`${file}: a core file holds a placeholder (${PLACEHOLDER.exec(readFileSync(join(root, file), "utf8"))[0]}); it would differ in every repository`);
    }
  }
  return { manifest: { version: versionOf(files), files }, problems };
}

const isTemplate = (root) => existsSync(join(root, "tools", "init.mjs"));

// ---------------------------------------------------------------- overrides

export { parseOverrides };

/** The rule ids the core guides hold. */
export function ruleIds(root, manifest) {
  const ids = new Set();
  for (const file of Object.keys(manifest?.files ?? {}).filter((file) => file.endsWith(".md"))) {
    const path = join(root, file);
    if (!existsSync(path)) continue;
    for (const match of readFileSync(path, "utf8").matchAll(RULE_ID)) ids.add(match[1]);
  }
  return ids;
}

/** The problems of the core and the overrides, and the overrides in force. */
export function checkCore(root = ROOT) {
  const problems = [];
  const manifest = readManifest(root);
  const template = isTemplate(root);
  if (!manifest) {
    problems.push(
      template
        ? `${MANIFEST}: missing; run "node tools/core.mjs manifest --write"`
        : `${MANIFEST}: missing. A repository made from the template keeps it: restore it with "node tools/core.mjs sync --from <template> --apply"`,
    );
    return { problems, active: [] };
  }

  if (template) {
    const { manifest: made, problems: found } = buildManifest(root);
    problems.push(...found);
    if (JSON.stringify(made.files) !== JSON.stringify(manifest.files)) {
      problems.push(`${MANIFEST}: stale, a core file changed; run "node tools/core.mjs manifest --write" and commit it`);
    }
  } else {
    for (const [file, hash] of Object.entries(manifest.files)) {
      const actual = hashOf(root, file);
      if (actual === undefined) problems.push(`${file}: a core file is missing; restore it with "node tools/core.mjs sync --from <template> --apply"`);
      else if (actual !== hash) {
        problems.push(
          `${file}: a core file differs from the template's. Never edit one: put a departure from a rule in docs/guide/overrides.md, ` +
            `or restore the file with "node tools/core.mjs sync --from <template> --overwrite"`,
        );
      }
    }
  }

  const rules = ruleIds(root, manifest);
  const { records } = loadRecords(root);
  const adrs = new Map(records.filter((record) => record.kind === "adr").map((record) => [record.id, record]));
  const active = [];
  for (const row of parseOverrides(root)) {
    const label = `docs/guide/overrides.md: ${row.rule || "(a row with no rule)"}`;
    if (!rules.has(row.rule)) problems.push(`${label}: not a core rule id (the id is the word in square brackets that starts a rule)`);
    if (!row.override) problems.push(`${label}: says nothing in "Override"`);
    if (!row.why) problems.push(`${label}: gives no reason in "Why"`);
    const adr = /\bADR-\d{4}\b/.exec(row.adr)?.[0];
    if (!adr) problems.push(`${label}: names no ADR; an override is a decision, so it has one`);
    else if (!adrs.has(adr)) problems.push(`${label}: ${adr} does not exist`);
    else if (!isAccepted(adrs.get(adr).data)) {
      problems.push(`${label}: ${adr} is ${adrs.get(adr).data.status ?? "not accepted"}; the owner must accept it first`);
    } else active.push({ ...row, adr });
  }
  return { problems, active };
}

// ---------------------------------------------------------------- status and sync

/**
 * What the template changed in each core file since this repository synced.
 * States: current, outdated (the template changed, this copy is untouched: safe to update), new, missing (deleted here),
 * edited (changed here, the template unchanged), conflict (changed on both sides), removed (the template dropped it).
 */
export function planSync(root, templateRoot) {
  const wanted = readManifest(templateRoot);
  if (!wanted) throw new Error(`${templateRoot} has no ${MANIFEST}: it is not a template, or its manifest was not made`);
  const installed = readManifest(root)?.files ?? {};
  const entries = [];
  for (const [file, templateHash] of Object.entries(wanted.files)) {
    const was = installed[file];
    const actual = hashOf(root, file);
    let state;
    if (actual === templateHash) state = "current";
    else if (actual === undefined) state = was === undefined ? "new" : "missing";
    else if (was === undefined) state = "conflict";
    else if (actual === was) state = "outdated";
    else state = was === templateHash ? "edited" : "conflict";
    entries.push({ file, state, templateHash });
  }
  for (const file of Object.keys(installed)) if (!(file in wanted.files)) entries.push({ file, state: "removed" });
  return { entries, wanted };
}

const SAFE = new Set(["outdated", "new", "missing"]);

/** Copies what the plan allows, moves the installed manifest forward, and returns what it did. */
export function sync(root, templateRoot, { apply = false, overwrite = false } = {}) {
  const { entries, wanted } = planSync(root, templateRoot);
  const copied = [];
  const kept = [];
  for (const entry of entries) {
    if (entry.state === "current" || entry.state === "removed") continue;
    if (SAFE.has(entry.state) || overwrite) copied.push(entry);
    else kept.push(entry);
  }
  if (apply) {
    for (const { file } of copied) {
      const destination = join(root, file);
      mkdirSync(dirname(destination), { recursive: true });
      writeFileSync(destination, readFileSync(join(templateRoot, file)));
    }
    const installed = readManifest(root)?.files ?? {};
    const files = {};
    for (const { file, state, templateHash } of entries) {
      if (state === "removed") continue;
      const took = state === "current" || copied.some((entry) => entry.file === file);
      if (took) files[file] = templateHash;
      else if (installed[file] !== undefined) files[file] = installed[file];
    }
    writeFileSync(join(root, MANIFEST), `${JSON.stringify({ version: versionOf(files), files }, null, 2)}\n`);
    // the commit the repository has caught up with: only when nothing was kept back
    const versionPath = join(root, ".template-version");
    if (kept.length === 0 && existsSync(versionPath)) {
      const text = readFileSync(versionPath, "utf8").replace(/^template-commit: .*$/m, `template-commit: ${commitOf(templateRoot)}`);
      writeFileSync(versionPath, text);
    }
  }
  return { entries, copied, kept, wantedVersion: wanted.version };
}

// ---------------------------------------------------------------- main

function option(argv, name) {
  const at = argv.indexOf(name);
  return at < 0 ? undefined : argv[at + 1];
}

function main(argv) {
  const [command] = argv;
  try {
    if (command === "manifest") {
      const { manifest, problems } = buildManifest();
      if (problems.length) return report("core", problems);
      if (argv.includes("--write")) {
        writeFileSync(join(ROOT, MANIFEST), `${JSON.stringify(manifest, null, 2)}\n`);
        console.log(`core: ${MANIFEST} written, ${Object.keys(manifest.files).length} core files, version ${manifest.version}`);
      } else {
        const current = readManifest();
        const same = current && JSON.stringify(current.files) === JSON.stringify(manifest.files);
        console.log(same ? "core: manifest current" : "core: manifest is stale; run with --write");
        if (!same) process.exitCode = 1;
      }
    } else if (command === "check") {
      const { problems, active } = checkCore();
      for (const row of active) console.log(`override in force: [${row.rule}] ${row.override} (${row.adr})`);
      report("core", problems);
    } else if (command === "status" || command === "sync") {
      const from = option(argv, "--from");
      if (!from) throw new Error(`${command} needs --from <template folder>`);
      const templateRoot = resolve(from);
      const apply = command === "sync" && argv.includes("--apply");
      const result = sync(ROOT, templateRoot, command === "sync" ? { apply, overwrite: argv.includes("--overwrite") } : { apply: false });
      const counts = {};
      for (const { file, state } of result.entries) {
        counts[state] = (counts[state] ?? 0) + 1;
        if (state !== "current") console.log(`${state.padEnd(9)} ${file}`);
      }
      console.log(`core: ${Object.entries(counts).map(([state, n]) => `${n} ${state}`).join(", ")}`);
      if (command === "status") {
        if (result.copied.length) console.log("core: run `node tools/core.mjs sync --from <template> --apply` to take the safe changes in");
      } else if (apply) {
        console.log(`core: ${result.copied.length} file(s) copied; ${result.kept.length} kept back`);
      } else console.log("core: dry run; add --apply to copy");
      if (result.kept.length) {
        console.log("core: kept back, edited here. Never edit a core file: put the departure in docs/guide/overrides.md, or use --overwrite to restore it:");
        for (const { file } of result.kept) console.log(`  git diff --no-index ${file} <template>/${file}`);
      }
    } else {
      console.error("usage: core.mjs manifest [--write] | check | status --from <template> | sync --from <template> [--apply] [--overwrite]");
      process.exitCode = 2;
    }
  } catch (error) {
    console.error(`core: ${error.message}`);
    process.exitCode = 1;
  }
}

if (process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url) main(process.argv.slice(2));
