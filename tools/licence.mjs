// Licences, one per area: a light check of the REUSE specification (reuse.software), which says in a form a program can read which
// licence covers each file of a repository. docs/guide/rules.md, Licensing, holds the rules; the REUSE project's `reuse lint` is the
// authority, and this check needs nothing installed.
//   node tools/licence.mjs check     every file covered, every licence in use has its text in LICENSES/, none unused, LICENSE is the main one
//   node tools/licence.mjs summary   which licence covers how many files, area by area
// What it reads: `REUSE.toml` files (at the root and in folders: a table's paths are relative to its file; the last table that matches a
// file in one file applies), SPDX licence and copyright headers, and `<file>.license` files. It reads only the simple form of
// REUSE.toml the template writes; for more, run `reuse lint`.
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { ROOT, readText, repoFiles, report } from "./lib/lib.mjs";
import { judge, reportFound } from "./lib/overrides.mjs";

// ---------------------------------------------------------------- REUSE.toml

/** Reads the simple form of REUSE.toml: `version`, and `[[annotations]]` tables of strings and lists of strings. */
export function parseReuseToml(text, name = "REUSE.toml") {
  const annotations = [];
  let version;
  let current;
  const lines = text.split(/\r?\n/);
  const strip = (line) => {
    let quote = "";
    for (let i = 0; i < line.length; i++) {
      const ch = line[i];
      if (quote) {
        if (ch === "\\" && quote === '"') i++;
        else if (ch === quote) quote = "";
      } else if (ch === '"' || ch === "'") quote = ch;
      else if (ch === "#") return line.slice(0, i);
    }
    return line;
  };
  const string = (raw) => {
    const value = raw.trim();
    if (/^"(?:[^"\\]|\\.)*"$/.test(value)) return JSON.parse(value);
    if (/^'[^']*'$/.test(value)) return value.slice(1, -1);
    throw new Error(`${raw.trim()} is not a string`);
  };
  for (let i = 0; i < lines.length; i++) {
    let line = strip(lines[i]).trim();
    if (line === "") continue;
    const fail = (why) => new Error(`${name} line ${i + 1}: ${why}. This check reads only the simple form; run "reuse lint" for the rest`);
    if (line === "[[annotations]]") {
      current = { paths: [], copyright: [], spdx: [], precedence: "closest", line: i + 1 };
      annotations.push(current);
      continue;
    }
    if (line.startsWith("[")) throw fail(`${line} is not a table this check reads`);
    const match = /^([A-Za-z][\w-]*)\s*=\s*(.*)$/.exec(line);
    if (!match) throw fail(`"${line}" is not a key = value`);
    let [, key, value] = match;
    // a list may run over several lines
    while (value.trim().startsWith("[") && !/\]\s*$/.test(value) && i + 1 < lines.length) value += ` ${strip(lines[++i]).trim()}`;
    const values = () => {
      const trimmed = value.trim();
      if (!trimmed.startsWith("[")) return [string(trimmed)];
      const inner = trimmed.replace(/^\[/, "").replace(/,?\s*\]\s*$/, "").trim();
      if (inner === "") return [];
      return inner.split(/,(?=(?:[^"']|"[^"]*"|'[^']*')*$)/).map((item) => string(item));
    };
    if (key === "version") version = Number(value);
    else if (!current) throw fail(`${key} is outside a [[annotations]] table`);
    else if (key === "path") current.paths = values();
    else if (key === "precedence") current.precedence = string(value);
    else if (key === "SPDX-License-Identifier") current.spdx = values();
    else if (key === "SPDX-FileCopyrightText") current.copyright = values();
    else if (key !== "SPDX-FileContributor") throw fail(`the key ${key} is not one this check reads`);
  }
  return { version, annotations };
}

/** A REUSE glob as a regular expression: `*` within a folder, `**` across folders. */
export function globToRegExp(glob) {
  let out = "";
  for (let i = 0; i < glob.length; i++) {
    const ch = glob[i];
    if (ch === "\\" && i + 1 < glob.length) out += glob[++i].replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    else if (ch === "*" && glob[i + 1] === "*") {
      i++;
      if (glob[i + 1] === "/") {
        i++;
        out += "(?:.*/)?";
      } else out += ".*";
    } else if (ch === "*") out += "[^/]*";
    else out += ch.replace(/[.+?^${}()|[\]\\]/g, "\\$&");
  }
  return new RegExp(`^${out}$`);
}

/** The identifiers an SPDX expression names (`A OR B`, `A WITH exception`, parentheses). */
export function spdxIds(expression) {
  return expression
    .split(/\s+(?:AND|OR|WITH)\s+|[()]/)
    .map((id) => id.trim())
    .filter(Boolean);
}

// ---------------------------------------------------------------- what covers each file

// The tags are written in pieces, so that this file does not carry one itself: a REUSE tool would read it as a header. A tag counts
// only at the start of a line, after a comment mark, never in the middle of a sentence that talks about it.
const LICENCE_TAG = "SPDX-" + "License-" + "Identifier";
const COPYRIGHT_TAG = "SPDX-" + "FileCopyrightText";
const HEADER_LICENCE = new RegExp(`^[\\s#/*;<!>%-]*${LICENCE_TAG}:[ \\t]*(\\S[^\\n\\r]*)$`, "m");
const HEADER_COPYRIGHT = new RegExp(`^[\\s#/*;<!>%-]*${COPYRIGHT_TAG}:[ \\t]*(\\S[^\\n\\r]*)$`, "m");
/** Not covered files: the licence texts, the REUSE.toml files and the `.license` files that carry information for another. */
const EXEMPT = /^(LICENSES\/|.*\.license$|(.*\/)?REUSE\.toml$|\.reuse\/)/;

function clean(value) {
  return value.replace(/\s*(-->|\*\/)\s*$/, "").trim();
}

/** The licence information a file carries: in its header, or in its `<file>.license` beside it. */
function inFile(root, file, files) {
  const sidecar = `${file}.license`;
  const text = files.includes(sidecar) ? readText(root, sidecar) : readText(root, file)?.slice(0, 8192);
  if (!text) return undefined;
  const licence = HEADER_LICENCE.exec(text);
  if (!licence) return undefined;
  const copyright = HEADER_COPYRIGHT.exec(text);
  return { spdx: [clean(licence[1])], copyright: copyright ? [clean(copyright[1])] : [], source: files.includes(sidecar) ? sidecar : file };
}

/**
 * What covers every file git holds: `{ covered: Map(file → { spdx, copyright, source }), uncovered: [file], problems: [string] }`.
 * Within one REUSE.toml the last table that matches a file applies; a header in the file wins over a table unless the table says
 * `precedence = "override"`; a closer REUSE.toml wins over a farther one.
 */
export function coverage(root = ROOT, files = repoFiles(root)) {
  const problems = [];
  const tomls = files
    .filter((file) => file === "REUSE.toml" || file.endsWith("/REUSE.toml"))
    .map((file) => {
      const dir = file === "REUSE.toml" ? "" : file.slice(0, -"/REUSE.toml".length);
      try {
        const parsed = parseReuseToml(readFileSync(join(root, file), "utf8"), file);
        if (parsed.version !== 1) problems.push(`${file}: version must be 1 (the REUSE.toml version this check reads)`);
        parsed.annotations.forEach((annotation) => {
          const where = `${file} line ${annotation.line}`;
          if (annotation.paths.length === 0) problems.push(`${where}: a table has no path`);
          if (annotation.spdx.length === 0) problems.push(`${where}: a table has no SPDX-License-Identifier`);
          if (annotation.copyright.length === 0) problems.push(`${where}: a table has no SPDX-FileCopyrightText`);
          annotation.matchers = annotation.paths.map(globToRegExp);
        });
        return { file, dir, annotations: parsed.annotations };
      } catch (error) {
        problems.push(error.message);
        return { file, dir, annotations: [] };
      }
    })
    .sort((a, b) => b.dir.length - a.dir.length); // the closest folder first

  const covered = new Map();
  const uncovered = [];
  for (const file of files) {
    if (EXEMPT.test(file)) continue;
    // per REUSE.toml, the last table that matches
    const matches = [];
    for (const toml of tomls) {
      if (toml.dir !== "" && !file.startsWith(`${toml.dir}/`)) continue;
      const relative = toml.dir === "" ? file : file.slice(toml.dir.length + 1);
      const last = toml.annotations.filter((annotation) => annotation.matchers?.some((matcher) => matcher.test(relative))).at(-1);
      if (last) matches.push(last);
    }
    const header = inFile(root, file, files);
    const override = matches.find((annotation) => annotation.precedence === "override");
    let info;
    if (override) info = { spdx: override.spdx, copyright: override.copyright, source: "REUSE.toml (override)" };
    else if (header) {
      info = header;
      if (header.copyright.length === 0) problems.push(`${header.source}: a header names a licence but no SPDX-FileCopyrightText`);
    } else if (matches[0]) info = { spdx: matches[0].spdx, copyright: matches[0].copyright, source: "REUSE.toml" };
    if (matches.some((annotation) => annotation.precedence === "aggregate") && info) {
      for (const annotation of matches.filter((candidate) => candidate.precedence === "aggregate")) {
        info = { ...info, spdx: [...new Set([...info.spdx, ...annotation.spdx])] };
      }
    }
    if (info) covered.set(file, info);
    else uncovered.push(file);
  }
  return { covered, uncovered, problems };
}

const normalise = (text) => text.replace(/\r\n/g, "\n").replace(/\s+/g, " ").trim();

/** What is wrong with the repository's licences, as `{ rule, message }`. */
export function findLicenceProblems(root = ROOT, files = repoFiles(root)) {
  const found = [];
  const add = (message, rule = "lic.reuse") => found.push({ rule, message });
  const { covered, uncovered, problems } = coverage(root, files);
  problems.forEach((message) => add(message));

  if (uncovered.length > 0) {
    const shown = uncovered.slice(0, 8).join(", ");
    add(`${uncovered.length} file(s) have no licence: ${shown}${uncovered.length > 8 ? ", ..." : ""}. Add a table to REUSE.toml, a header, or a <file>.license`);
  }

  const used = new Set();
  for (const { spdx } of covered.values()) for (const expression of spdx) for (const id of spdxIds(expression)) used.add(id);
  const texts = new Set(
    existsSync(join(root, "LICENSES")) ? readdirSync(join(root, "LICENSES")).filter((name) => name.endsWith(".txt")).map((name) => name.slice(0, -4)) : [],
  );
  for (const id of used) {
    if (!/^[A-Za-z0-9.+-]+$/.test(id)) add(`${id} is not an SPDX identifier (letters, digits, . + -; a LicenseRef-<name> for one SPDX does not list)`);
    else if (!texts.has(id)) add(`LICENSES/${id}.txt is missing: a file is licensed under ${id}. "reuse download ${id}" fetches the official text`);
  }
  for (const id of texts) if (!used.has(id)) add(`LICENSES/${id}.txt is unused: no file is licensed under ${id}; remove it, or cover the files that use it`);

  // LICENSE at the root is the text of the main licence: the one that covers README.md (the project's own work)
  const licenceFile = join(root, "LICENSE");
  const main = covered.get("README.md")?.spdx[0] ?? covered.values().next().value?.spdx[0];
  if (existsSync(licenceFile) && main && texts.has(main)) {
    const same = normalise(readFileSync(licenceFile, "utf8")) === normalise(readFileSync(join(root, "LICENSES", `${main}.txt`), "utf8"));
    if (!same) add(`LICENSE is not the text of the main licence, ${main} (LICENSES/${main}.txt): GitHub reads LICENSE to name the licence`, "lic.root-license");
  }
  return found;
}

/** The problems that stand: those of an overridden rule are left out. */
export function checkLicences(root = ROOT, files = repoFiles(root)) {
  return judge(root, findLicenceProblems(root, files)).problems;
}

/** `{ licence, files, areas }` for each licence in use: the top-level folders it covers, with counts. */
export function summarise(root = ROOT, files = repoFiles(root)) {
  const { covered } = coverage(root, files);
  const byLicence = new Map();
  for (const [file, { spdx }] of covered) {
    const key = spdx.join(" AND ");
    const area = file.includes("/") ? `${file.split("/")[0]}/` : "(root files)";
    const entry = byLicence.get(key) ?? { licence: key, files: 0, areas: new Map() };
    entry.files++;
    entry.areas.set(area, (entry.areas.get(area) ?? 0) + 1);
    byLicence.set(key, entry);
  }
  return [...byLicence.values()].sort((a, b) => b.files - a.files);
}

function main(argv) {
  const [command] = argv;
  if (command === "check") reportFound("licence", findLicenceProblems(), ROOT);
  else if (command === "summary") {
    for (const { licence, files, areas } of summarise()) {
      console.log(`${licence}: ${files} file(s)`);
      for (const [area, n] of [...areas].sort(([a], [b]) => a.localeCompare(b))) console.log(`  ${area} ${n}`);
    }
  } else {
    console.error("usage: licence.mjs check | summary");
    process.exitCode = 2;
  }
}

if (process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url) main(process.argv.slice(2));
