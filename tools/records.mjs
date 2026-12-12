// The records: checks them, makes their indexes from front matter, makes a new one from its template, and lints their prose.
//   node tools/records.mjs check                 ids, front matter, links between records, requirement and part tables, the tests that
//                                                name requirements, the commits, files and requirements records name, the plan's
//                                                items, made indexes
//   node tools/records.mjs index [--write]       the indexes made from front matter (--write puts them in the READMEs and sets each
//                                                feature's status from its requirement rows, else the indexes are checked)
//   node tools/records.mjs new <kind> "<title>"  a record from its template, with the next number (kind: adr, feat, bug, res, tst)
//   node tools/records.mjs lint [paths]          advisory prose rules (docs/guide/writing.md): long sentences, steps, EARS. Never fails.
// A kind whose folder is absent is skipped, so a repository can drop a kind it does not use.
import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { basename, join, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { asList, parseFrontMatter } from "./lib/frontmatter.mjs";
import { ROOT, everExisted, git, isGitRepo, isPlaceholder, isShallow, pathIndex, readText, repoFiles } from "./lib/lib.mjs";
import { judge, overriddenRules, reportFound } from "./lib/overrides.mjs";
import * as project from "./project-checks.mjs";

/** Which files are tests: the repository's own pattern (tools/project-checks.mjs), else every file under a folder named `tests`. */
const TEST_FILES = project.TEST_FILES ?? /(^|\/)tests\//;
/** A test naming requirements: `FEAT-0012 R3`, or several as `FEAT-0012 R1, R2 and R5`. */
const NAMED = /\b(FEAT-\d{4})[ \t]+(R\d+(?:(?:[ \t]*,[ \t]*|[ \t]+and[ \t]+)R\d+)*)/g;

const ID = /\b(ADR|FEAT|BUG|RES|TST)-\d{4,5}\b/g;
const LINK_FIELDS = ["supersedes", "amends", "builds-on", "refines", "relates-to", "merges", "decided-by", "informs", "trials", "feature"];

/**
 * The kinds of record: folder, id prefix and digits, the front matter fields required and allowed, the statuses allowed, and when a
 * record is still a draft that may hold its template's text (a kind with no status is always one).
 */
export const KINDS = {
  adr: {
    dir: "docs/adrs",
    prefix: "ADR",
    digits: 4,
    required: ["id", "title", "summary", "date", "deciders"],
    fields: ["id", "title", "summary", "date", "updated", "deciders", "status", "parts", "supersedes", "amends", "builds-on", "refines", "relates-to", "merges"],
    draft: (data) => {
      const statuses = text(data.status) ? [data.status] : Object.values(data.parts ?? {});
      return statuses.every((status) => /^(Proposed|Withdrawn)/.test(String(status)));
    },
    statuses: ["Proposed", "Accepted", "Deprecated", "Superseded", "Withdrawn"],
    prefixMatch: true, // `Superseded by ADR-0007`, `Accepted (first slice)`
    extra: ["README.md", "template.md", "priorities.md"],
  },
  feat: {
    dir: "docs/features",
    prefix: "FEAT",
    digits: 4,
    required: ["id", "title", "status", "area"],
    fields: ["id", "title", "status", "area", "components", "decided-by", "trials", "guide"],
    draft: (data) => data.status === "Planned",
    statuses: ["Built", "Partly", "Planned"],
    extra: ["README.md", "template.md"],
  },
  bug: {
    dir: "docs/bugs",
    prefix: "BUG",
    digits: 4,
    required: ["id", "title", "status", "disposition", "type", "severity", "found-on"],
    fields: ["id", "title", "status", "disposition", "type", "severity", "found-on", "found-in", "found-by", "phase", "feature", "requirement", "components", "introduced", "fixed", "shown-by"],
    draft: (data) => data.status === "Open",
    statuses: ["Open", "Fixed", "Not fixed"],
    extra: ["README.md", "template.md"],
  },
  res: {
    dir: "docs/research",
    prefix: "RES",
    digits: 4,
    required: ["id", "title", "summary", "date"],
    fields: ["id", "title", "summary", "date", "folder", "informs", "method"],
    draft: () => true,
    extra: ["README.md", "template.md"],
  },
  tst: {
    dir: "docs/trials",
    prefix: "TST",
    digits: 5,
    required: ["id", "title", "status"],
    fields: ["id", "title", "status", "shown-by"],
    draft: (data) => data.status === "Target",
    statuses: ["Target", "In progress", "Covered"],
    extra: ["README.md", "template.md"],
  },
};

const BUG_TYPES = ["function", "data", "security", "interface", "performance", "documentation"];
const BUG_SEVERITIES = ["critical", "major", "minor"];
const REQUIREMENT_STATUSES = ["Built", "Partly", "Planned"];

/** Reads every record of every kind present: `{ kind, id, number, file, path, data, body }`. */
export function loadRecords(root = ROOT) {
  const records = [];
  const problems = [];
  for (const [kind, spec] of Object.entries(KINDS)) {
    const dir = join(root, spec.dir);
    if (!existsSync(dir)) continue;
    const pattern = new RegExp(`^${spec.prefix}-(\\d+)\\.md$`);
    for (const file of readdirSync(dir, { withFileTypes: true })) {
      if (!file.isFile() || !file.name.endsWith(".md")) continue;
      if (spec.extra.includes(file.name)) continue;
      const path = `${spec.dir}/${file.name}`;
      const match = pattern.exec(file.name);
      if (!match || match[1].length !== spec.digits) {
        problems.push({ rule: "rec.file-is-id", message: `${path}: a record's file is named by its id alone (${spec.prefix}-${"N".repeat(spec.digits)}.md)` });
        continue;
      }
      const text = readFileSync(join(dir, file.name), "utf8");
      const parsed = parseFrontMatter(text);
      if (!parsed) {
        problems.push({ rule: "rec.front-matter", message: `${path}: no front matter (the file must start with a --- block)` });
        continue;
      }
      records.push({
        kind,
        id: `${spec.prefix}-${match[1]}`,
        number: Number(match[1]),
        file: file.name,
        path,
        data: parsed.data,
        body: parsed.body,
        skipped: parsed.skipped,
      });
    }
  }
  return { records, problems };
}

const text = (value) => (typeof value === "string" ? value : "");
const empty = (value) => value === undefined || value === "" || (typeof value === "object" && !Array.isArray(value) && Object.keys(value).length === 0) || (Array.isArray(value) && value.length === 0);

function statusAllowed(spec, status) {
  if (!spec.statuses) return true;
  return spec.prefixMatch ? spec.statuses.some((allowed) => status.startsWith(allowed)) : spec.statuses.includes(status);
}

/** The rows of a Markdown table whose first cell is `R<n>`: `[{ id, status, text }]`. */
function requirementRows(body) {
  const rows = [];
  for (const line of body.split("\n")) {
    const match = /^\|\s*(R\d+)\s*\|(.*)\|\s*([^|]*?)\s*\|\s*$/.exec(line);
    if (match) rows.push({ id: match[1], text: match[2].trim(), status: match[3].trim() });
  }
  return rows;
}

/** The status a feature has when its requirement rows say what is built; none of its rows leaves it Planned. */
function statusOfRows(rows) {
  if (rows.every((row) => row.status === "Planned")) return "Planned";
  return rows.every((row) => row.status === "Built") ? "Built" : "Partly";
}

/**
 * Whether a value or a table row still holds its template's text: `<what to write>`, an id such as `FEAT-NNNN`, or the date's
 * pattern. What stands in backticks is the writer's own text, and so is a link in angle brackets.
 */
function isTemplateText(value) {
  const own = String(value).replace(/`[^`]*`/g, "").replace(/<(https?:|mailto:)[^>]*>/gi, "");
  return /<[a-z][^>]*>/i.test(own) || /\b(ADR|FEAT|BUG|RES|TST)-N{4,5}\b/.test(own) || own.trim() === "YYYY-MM-DD";
}

/** The lines under a `## <title>` heading, up to the next one. */
function sectionLines(body, title) {
  const lines = body.split("\n");
  const start = lines.findIndex((line) => line.trim() === `## ${title}`);
  if (start < 0) return [];
  const end = lines.findIndex((line, index) => index > start && /^## /.test(line));
  return lines.slice(start + 1, end < 0 ? lines.length : end);
}

/** The rows of the tables in an ADR's Evidence section, without their header and rule lines. */
function evidenceRows(body) {
  const lines = sectionLines(body, "Evidence").filter((line) => line.startsWith("|"));
  return lines.filter((line, index) => !/^\|[\s:|-]+$/.test(line.trim()) && !/^\|[\s:|-]+$/.test((lines[index + 1] ?? "").trim()));
}

/**
 * The requirements a record's "Shown by" section shows without a test: a line that names `R<n>` and a trial, a research report or a
 * file of the repository that exists.
 */
function shownOtherwise(body, root, ids) {
  const shown = new Set();
  for (const line of sectionLines(body, "Shown by")) {
    const proofs = [
      ...[...line.matchAll(/\b(?:RES-\d{4}|TST-\d{5})\b/g)].map((match) => ids.has(match[0])),
      ...[...line.matchAll(/`([^`\s]+\/[^`\s]+)`/g)].map((match) => existsSync(join(root, match[1].replace(/#.*$/, "")))),
    ];
    if (proofs.some(Boolean)) for (const [id] of line.matchAll(/\bR\d+\b/g)) shown.add(id);
  }
  return shown;
}

/**
 * Every requirement a test of the repository names: `[{ file, line, feature, requirement }]`. In the template itself (init.mjs is
 * still there) the tests are the tools' own and their ids are made up, so none is read.
 */
export function namedByTests(root = ROOT) {
  if (existsSync(join(root, "tools", "init.mjs"))) return [];
  const named = [];
  for (const file of repoFiles(root).filter((file) => TEST_FILES.test(file))) {
    const content = readText(root, file);
    if (content === undefined) continue;
    content.split("\n").forEach((line, index) => {
      for (const [, feature, list] of line.matchAll(NAMED)) {
        for (const [requirement] of list.matchAll(/R\d+/g)) named.push({ file, line: index + 1, feature, requirement });
      }
    });
  }
  return named;
}

// ---------------------------------------------------------------- what records and the plan name

/** Where in a file or a record a path may point: `#section`, `::a test` or `:12` after it is not part of the path. */
const barePath = (written) => String(written).replace(/(#|::).*$/, "").replace(/:\d+(-\d+)?$/, "").replace(/\/+$/, "");

/**
 * The paths of the repository a line names. A word is read as a path when it has a `/` and either starts with a folder the repository
 * has or ends in a name with an extension, so `application/json`, a route such as `/api/x` and a pattern are left alone. With
 * `ownFolder`, only the first test counts: a path into a dependency is not the repository's.
 */
function pathsNamed(words, paths, { ownFolder = false } = {}) {
  return words.filter((written) => {
    if (!written.includes("/") || /\s|:\/\/|[*<>{}$?|]|^(\/|\.\.?\/|~|@)|^(node_modules|vendor)\//.test(written)) return false;
    const path = barePath(written);
    if (paths.has(path.split("/")[0])) return true;
    return !ownFolder && /\.[A-Za-z0-9]{1,8}$/.test(path);
  });
}

const inBackticks = (line) => [...line.matchAll(/`([^`]+)`/g)].map((match) => match[1]);

/** Whether git can be asked about every commit there is. */
const hasHistory = (root) => isGitRepo(root) && !isShallow(root);

function isCommit(root, name) {
  try {
    git(["cat-file", "-e", `${name}^{commit}`], root);
    return true;
  } catch {
    return false;
  }
}

/** The commits a defect names, as `[{ field, written }]`; the template's text is not one. */
function commitsNamed(data) {
  return ["introduced", "fixed"].flatMap((field) =>
    asList(data[field])
      .filter((item) => !isPlaceholder(item))
      .flatMap((item) => String(item).split(/[\s,]+/))
      .filter(Boolean)
      .map((written) => ({ field, written })),
  );
}

/** What a defect or a trial names: its requirement, its commits and its proof. */
function proofProblems(root, record, context) {
  const { data } = record;
  const found = [];
  const add = (rule, message) => found.push({ rule, message: `${record.path}: ${message}` });
  const gone = (message) => add("rec.references-exist", message);

  if (record.kind === "bug") {
    const requirement = text(data.requirement);
    const features = asList(data.feature)
      .flatMap((item) => String(item).match(/FEAT-\d{4}/g) ?? [])
      .filter((id) => context.ids.has(id));
    if (/^R\d+$/.test(requirement) && features.length && !features.some((id) => context.requirements.has(`${id} ${requirement}`))) {
      gone(`requirement ${requirement} is not a row of ${features.join(" or ")}`);
    }
    for (const { field, written } of commitsNamed(data)) {
      if (!/^[0-9a-f]{7,40}$/i.test(written)) gone(`"${field}" names "${written}", which is not a commit's hash (7 to 40 characters)`);
      else if (context.history && !isCommit(root, written)) gone(`"${field}" names ${written}, which is not a commit of this repository`);
    }
  }

  const proofs = asList(data["shown-by"]).filter((item) => !isPlaceholder(item));
  const isFile = (proof) => context.files.has(barePath(proof));
  if (!KINDS[record.kind].draft(data)) {
    for (const proof of proofs) if (!isFile(proof)) gone(`"shown-by" names ${proof}, which is not a file of the repository`);
  }
  const done = record.kind === "bug" ? data.status === "Fixed" : data.status === "Covered";
  if (done && !proofs.some(isFile)) {
    add("rec.proof-named", `a ${data.status} ${record.kind === "bug" ? "defect" : "trial"} names, in "shown-by", at least one file of the repository that proves it`);
  }
  return found;
}

/**
 * The files a feature says its code is in, and the files and records an ADR's evidence names. An ADR is not rewritten, so a path that
 * history had is enough there.
 */
function pointerProblems(root, record, context) {
  if (KINDS[record.kind].draft(record.data)) return [];
  const found = [];
  const gone = (message) => found.push({ rule: "rec.references-exist", message: `${record.path}: ${message}` });

  if (record.kind === "feat") {
    for (const line of sectionLines(record.body, "Where in the code")) {
      for (const written of pathsNamed(inBackticks(line), context.paths)) {
        if (!context.paths.has(barePath(written))) gone(`"Where in the code" names \`${written}\`, which is not in the repository`);
      }
    }
  }

  if (record.kind === "adr") {
    for (const line of evidenceRows(record.body)) {
      // a cell that is one word is a path written without backticks
      const cells = line.split("|").map((cell) => cell.trim()).filter((cell) => !/\s|`|\]\(/.test(cell));
      for (const written of pathsNamed([...inBackticks(line), ...cells], context.paths, { ownFolder: true })) {
        const path = barePath(written);
        if (!context.paths.has(path) && !isShallow(root) && !everExisted(root, path)) gone(`the Evidence table names ${written}, which the repository never had`);
      }
      for (const [id, prefix] of line.matchAll(/\b(ADR|FEAT|BUG|RES|TST)-\d{4,5}\b/g)) {
        if (context.used.has(prefix) && !context.ids.has(id)) gone(`the Evidence table names ${id}, which has no record`);
      }
    }
  }
  return found;
}

/** A record an item of the plan names, with the part or the requirements it names of it. */
const TARGET = /\b(ADR|FEAT|BUG|RES|TST)-\d{4,5}\b(?:[ \t]+part[ \t]+([A-Z])\b|[ \t]+(R\d+(?:(?:[ \t]*,[ \t]*|[ \t]+and[ \t]+)R\d+)*))?/g;

/** Whether what an item names is done. A decision is never judged: an item may be the work of building an accepted one. */
function isFinished(record, requirements) {
  if (record.kind === "bug") return record.data.status !== "Open";
  if (record.kind === "tst") return record.data.status === "Covered";
  if (record.kind !== "feat") return false;
  if (requirements.length === 0) return record.data.status === "Built";
  const rows = requirementRows(record.body);
  return requirements.every((id) => rows.some((row) => row.id === id && row.status === "Built"));
}

/** What is wrong in the plan (docs/adrs/priorities.md): a name of nothing, and an item whose work is all done [rec.plan-orders]. */
function planProblems(root, records, context) {
  const path = `${KINDS.adr.dir}/priorities.md`;
  if (!existsSync(join(root, path))) return [];
  const byId = new Map(records.map((record) => [record.id, record]));
  const found = [];
  let column = -1; // the table's "Advances" column
  readFileSync(join(root, path), "utf8").split(/\r?\n/).forEach((line, index) => {
    const add = (message) => found.push({ rule: "rec.plan-orders", message: `${path}:${index + 1}: ${message}` });
    const targetsIn = (value) =>
      [...value.matchAll(TARGET)]
        .map((match) => ({ id: match[0].split(/\s/)[0], prefix: match[1], part: match[2], requirements: match[3]?.match(/R\d+/g) ?? [] }))
        .filter((target) => context.used.has(target.prefix));

    for (const { id, part, requirements } of targetsIn(line)) {
      const record = byId.get(id);
      if (!record) add(`names ${id}, which has no record`);
      else if (part && record.data.parts?.[part] === undefined) add(`names ${id} part ${part}, and it has no such part`);
      else for (const row of requirements) if (!context.requirements.has(`${id} ${row}`)) add(`names ${id} ${row}, and it has no such requirement`);
    }

    if (!line.startsWith("|")) return;
    const cells = line.split("|").map((cell) => cell.trim());
    if (cells.includes("Advances")) column = cells.indexOf("Advances");
    else if (column >= 0) {
      const targets = targetsIn(cells[column] ?? "");
      const done = targets.length > 0 && targets.every((target) => byId.has(target.id) && isFinished(byId.get(target.id), target.requirements));
      if (done) add("everything this item advances is done; a finished item leaves the plan");
    }
  });
  return found;
}

/** Says so when the commits defects name cannot be looked for, so that it is not taken for checked. */
export function uncheckedCommits(root = ROOT) {
  if (hasHistory(root) || overriddenRules(root).has("rec.references-exist")) return undefined;
  const named = loadRecords(root).records.some((record) => record.kind === "bug" && commitsNamed(record.data).length > 0);
  return named ? "note: git has no full history here, so the commits that defects name are not looked for" : undefined;
}

/** The status a part has in the table under an ADR's title (`| A | what | Proposed |`). */
function partRow(body, part) {
  const match = new RegExp(`^\\|\\s*${part}\\s*\\|.*\\|\\s*([^|]*?)\\s*\\|\\s*$`, "m").exec(body);
  return match?.[1];
}

/** The problems of the records: each a line `path: what is wrong`. */
export function findRecordProblems(root = ROOT) {
  const { records, problems } = loadRecords(root);
  const ids = new Set(records.map((record) => record.id));
  const featuresPresent = existsSync(join(root, KINDS.feat.dir));
  const named = featuresPresent ? namedByTests(root) : [];
  const tested = new Set(named.map((name) => `${name.feature} ${name.requirement}`));
  const requirements = new Set(
    records.filter((record) => record.kind === "feat").flatMap((record) => requirementRows(record.body).map((row) => `${record.id} ${row.id}`)),
  );
  for (const { file, line, feature, requirement } of named) {
    if (!requirements.has(`${feature} ${requirement}`)) {
      problems.push({ rule: "rec.requirement-shown", message: `${file}:${line}: names ${feature} ${requirement}, and no record has that requirement` });
    }
  }

  const files = new Set(repoFiles(root));
  const context = {
    ids,
    requirements,
    files,
    paths: pathIndex([...files]),
    history: hasHistory(root),
    used: new Set(Object.values(KINDS).filter((spec) => existsSync(join(root, spec.dir))).map((spec) => spec.prefix)),
  };
  problems.push(...planProblems(root, records, context));

  for (const record of records) {
    const spec = KINDS[record.kind];
    const { data, path } = record;
    if (record.kind === "bug" || record.kind === "tst") problems.push(...proofProblems(root, record, context));
    if (record.kind === "feat" || record.kind === "adr") problems.push(...pointerProblems(root, record, context));
    const fail = (message, rule = "rec.front-matter") => problems.push({ rule, message: `${path}: ${message}` });

    if (data.id !== record.id) fail(`front matter id is "${text(data.id)}", the file's id is ${record.id}`, "rec.file-is-id");
    for (const field of spec.required) if (empty(data[field])) fail(`front matter field "${field}" is missing or empty`);

    // nothing is dropped in silence: every line is read, and every field is one of its kind or the repository's own (`x-`)
    for (const { line, text: written } of record.skipped) {
      problems.push({ rule: "rec.known-fields", message: `${path}:${line}: this front matter line is not read: "${written}"` });
    }
    for (const field of Object.keys(data)) {
      if (!spec.fields.includes(field) && !field.startsWith("x-")) {
        fail(`"${field}" is not a field of this kind (${spec.fields.join(", ")}); a field of your own starts with "x-"`, "rec.known-fields");
      }
    }

    // past its draft status, a record says its own things
    if (!spec.draft(data)) {
      const left = (what) => fail(`${what} still holds the template's text; write it or delete it`, "rec.no-template-text");
      for (const [field, value] of Object.entries(data)) {
        const values = typeof value === "object" ? Object.values(value) : [value];
        if (values.some(isTemplateText)) left(`front matter field "${field}"`);
      }
      if (record.kind === "feat") for (const row of requirementRows(record.body)) if (isTemplateText(row.text)) left(`requirement ${row.id}`);
      if (record.kind === "adr" && evidenceRows(record.body).some(isTemplateText)) left("the Evidence table");
    }

    // status: one word of its kind, or for an ADR, `status` or a `parts` map
    if (record.kind === "adr") {
      const hasStatus = !empty(data.status);
      const hasParts = typeof data.parts === "object" && !Array.isArray(data.parts) && !empty(data.parts);
      if (hasStatus === hasParts) fail('an ADR has a "status", or "parts" with a status each, and not both');
      if (hasStatus && !statusAllowed(spec, text(data.status))) fail(`status "${text(data.status)}" is not one of ${spec.statuses.join(", ")}`);
      if (hasParts) {
        for (const [part, status] of Object.entries(data.parts)) {
          if (!statusAllowed(spec, status)) fail(`part ${part}: status "${status}" is not one of ${spec.statuses.join(", ")}`);
          const row = partRow(record.body, part);
          if (row === undefined) fail(`part ${part} has no row in the table of parts under the title`);
          else if (row !== status) fail(`part ${part}: the table says "${row}", the front matter "${status}"`);
        }
      }
    } else if (spec.statuses && !empty(data.status) && !statusAllowed(spec, text(data.status))) {
      fail(`status "${text(data.status)}" is not one of ${spec.statuses.join(", ")}`);
    }

    if (record.kind === "bug") {
      if (!empty(data.type) && !BUG_TYPES.includes(text(data.type))) fail(`type "${text(data.type)}" is not one of ${BUG_TYPES.join(", ")}`);
      if (!empty(data.severity) && !BUG_SEVERITIES.includes(text(data.severity))) fail(`severity "${text(data.severity)}" is not one of ${BUG_SEVERITIES.join(", ")}`);
      if (data.status === "Fixed" && empty(data.fixed)) fail('a Fixed defect names the commit that fixed it in "fixed"', "rec.defect-by-fix");
      if (featuresPresent && data.disposition === "defect") {
        if (empty(data.feature)) fail('a defect names the feature it breaks in "feature"', "rec.defect-by-fix");
        if (empty(data.requirement)) fail('a defect names the requirement it breaks in "requirement" (R1 ...)', "rec.defect-by-fix");
      }
    }

    if (record.kind === "feat") {
      const rows = requirementRows(record.body);
      const seen = new Set();
      for (const row of rows) {
        if (seen.has(row.id)) fail(`requirement ${row.id} appears twice`);
        seen.add(row.id);
        if (!REQUIREMENT_STATUSES.includes(row.status)) fail(`requirement ${row.id}: status "${row.status}" is not one of ${REQUIREMENT_STATUSES.join(", ")}`);
      }
      // a line that starts like a requirement row and is not one would leave the requirement unchecked
      for (const line of record.body.split("\n")) {
        const start = /^\s*\|\s*(R\d+)\s*\|/.exec(line);
        if (start && requirementRows(line).length === 0) fail(`requirement ${start[1]}: its row is not read; write it as "| id | requirement | status |"`);
      }
      if (spec.statuses.includes(data.status) && rows.every((row) => REQUIREMENT_STATUSES.includes(row.status))) {
        const derived = statusOfRows(rows);
        if (data.status !== derived) {
          fail(
            rows.length === 0
              ? `status is "${data.status}", and a feature with no requirement row is Planned`
              : `status is "${data.status}", its requirement rows say "${derived}"; run "node tools/records.mjs index --write"`,
            "rec.status-follows-rows",
          );
        }
      }
      const otherwise = shownOtherwise(record.body, root, ids);
      for (const row of rows) {
        if (row.status === "Built" && !tested.has(`${record.id} ${row.id}`) && !otherwise.has(row.id)) {
          fail(`requirement ${row.id} is Built, and no test names "${record.id} ${row.id}" and no "Shown by" line shows it`, "rec.requirement-shown");
        }
      }
    }

    // links: every id a relation names is a record
    const fields = record.kind === "adr" ? [...LINK_FIELDS, "status"] : LINK_FIELDS;
    for (const field of fields) {
      for (const item of asList(data[field])) {
        if (isPlaceholder(item)) continue;
        for (const [id] of String(item).matchAll(ID)) {
          if (!ids.has(id) && (field !== "feature" || featuresPresent)) fail(`"${field}" names ${id}, which has no record`);
        }
      }
    }
    if (record.kind === "bug" && !empty(data.requirement) && !/^R\d+$/.test(text(data.requirement)) && !isPlaceholder(text(data.requirement))) {
      fail(`requirement "${text(data.requirement)}" is not a requirement id (R1 ...)`);
    }
  }

  // the made indexes are current
  for (const [kind, spec] of Object.entries(KINDS)) {
    const readme = join(root, spec.dir, "README.md");
    if (!existsSync(readme)) continue;
    const current = readFileSync(readme, "utf8");
    const region = indexRegion(kind);
    const span = markerSpan(current, kind);
    if (!span) problems.push({ rule: "rec.indexes-made", message: `${spec.dir}/README.md: the index markers <!-- records:${kind}:start --> and <!-- records:${kind}:end --> are missing` });
    else if (current.slice(span.from, span.to) !== region(records)) problems.push({ rule: "rec.indexes-made", message: `${spec.dir}/README.md: the index is stale; run "node tools/records.mjs index --write"` });
  }
  return problems;
}

/** The problems of the records that stand, as lines `path: what is wrong`: those of an overridden rule are left out. */
export function checkRecords(root = ROOT) {
  return judge(root, findRecordProblems(root)).problems;
}

// ---------------------------------------------------------------- indexes

/** A value as a table cell. `<` is escaped outside backticks, or a template's `<what to write>` would be drawn as an unknown tag. */
const cell = (value) =>
  String(value ?? "")
    .replace(/\r?\n/g, " ")
    .replace(/\|/g, "\\|")
    .split("`")
    .map((part, index) => (index % 2 === 0 ? part.replace(/</g, "\\<") : part))
    .join("`")
    .trim();
const link = (record, from) => `[${record.id}](${from === record.kind ? "" : `../${KINDS[record.kind].dir.split("/")[1]}/`}${record.file})`;

function linksTo(ids, records, from) {
  const byId = new Map(records.map((record) => [record.id, record]));
  return ids
    .flatMap((item) => [...String(item).matchAll(ID)].map((match) => match[0]))
    .map((id) => (byId.has(id) ? link(byId.get(id), from) : id))
    .join(", ");
}

const ROWS = {
  adr: (record, records) => {
    const { data } = record;
    const status = !empty(data.status) ? text(data.status) : Object.entries(data.parts ?? {}).map(([part, value]) => `${part} ${value}`).join("; ");
    const features = records
      .filter((other) => other.kind === "feat" && asList(other.data["decided-by"]).some((item) => String(item).includes(record.id)))
      .map((other) => link(other, "adr"))
      .join(", ");
    return [link(record, "adr"), cell(data.summary || data.title), cell(status), features];
  },
  feat: (record, records) => {
    const rows = requirementRows(record.body);
    const defects = records
      .filter((other) => other.kind === "bug" && other.data.status === "Open" && other.data.disposition === "defect")
      .filter((other) => asList(other.data.feature).some((item) => String(item).includes(record.id)))
      .sort((a, b) => a.number - b.number)
      .map((other) => link(other, "feat"))
      .join(", ");
    return [
      `${link(record, "feat")} ${cell(record.data.title)}`,
      cell(record.data.area),
      cell(record.data.status),
      rows.length ? `${rows.filter((row) => row.status === "Built").length}/${rows.length}` : "",
      defects,
      linksTo(asList(record.data["decided-by"]), records, "feat"),
    ];
  },
  bug: (record, records) => {
    const feature = asList(record.data.feature)[0];
    const requirement = text(record.data.requirement);
    return [
      `${link(record, "bug")} ${cell(record.data.title)}`,
      feature ? `${linksTo([feature], records, "bug")}${requirement ? ` ${cell(requirement)}` : ""}` : "",
      cell(record.data.type),
      cell(record.data.severity),
      cell(record.data.status),
      cell(text(record.data.fixed)),
    ];
  },
  res: (record, records) => [
    `${link(record, "res")} ${cell(record.data.title)}`,
    cell(record.data.folder),
    cell(record.data.summary),
    linksTo(asList(record.data.informs), records, "res"),
  ],
  tst: (record) => [link(record, "tst"), cell(record.data.title), cell(record.data.status)],
};

const HEADERS = {
  adr: ["ADR", "Decision", "Status", "Features"],
  feat: ["Feature", "Area", "Status", "Built", "Open defects", "Decided by"],
  bug: ["Defect", "Feature", "Type", "Severity", "Status", "Fixed by"],
  res: ["Report", "Folder", "Summary", "ADRs it informs"],
  tst: ["Trial", "Use case", "Status"],
};

const SOURCE = {
  adr: "each ADR's front matter (summary, status or parts) and the features' (decided-by)",
  feat: "each feature's front matter and requirement rows, and the defects' front matter",
  bug: "each defect's front matter",
  res: "each report's front matter",
  tst: "each trial's front matter",
};

/** The text between a kind's two markers, as the index makes it; a function of the records. */
function indexRegion(kind) {
  return (records) => {
    const rows = records
      .filter((record) => record.kind === kind)
      .sort((a, b) => a.number - b.number)
      .map((record) => `| ${ROWS[kind](record, records).join(" | ")} |`);
    const header = HEADERS[kind];
    return [
      "",
      `<!-- Made by \`node tools/records.mjs index --write\` from ${SOURCE[kind]}: change those, not this table. -->`,
      "",
      `| ${header.join(" | ")} |`,
      `|${header.map(() => "---").join("|")}|`,
      ...rows,
      "",
      "",
    ].join("\n");
  };
}

/** Where the made region of a README starts and ends: just after the start marker, just before the end marker. */
function markerSpan(content, kind) {
  const start = `<!-- records:${kind}:start -->`;
  const end = `<!-- records:${kind}:end -->`;
  const from = content.indexOf(start);
  const to = content.indexOf(end);
  if (from < 0 || to < from) return undefined;
  return { from: from + start.length, to };
}

/**
 * Sets each feature's status from its requirement rows, and returns the changes. A feature with no row is left as it is: the check
 * reports it, since its writer must say what it requires. An override of the rule leaves the statuses to the writers.
 */
export function writeStatuses(root = ROOT) {
  if (overriddenRules(root).has("rec.status-follows-rows")) return [];
  const changed = [];
  for (const record of loadRecords(root).records.filter((record) => record.kind === "feat")) {
    const rows = requirementRows(record.body);
    if (rows.length === 0 || !rows.every((row) => REQUIREMENT_STATUSES.includes(row.status))) continue;
    const status = statusOfRows(rows);
    if (!KINDS.feat.statuses.includes(record.data.status) || record.data.status === status) continue;
    const path = join(root, record.path);
    // the first `status:` line of the file is the front matter's, which starts it
    writeFileSync(path, readFileSync(path, "utf8").replace(/^status:.*?(\r?)$/m, `status: ${status}$1`));
    changed.push({ id: record.id, status });
  }
  return changed;
}

/**
 * Makes the indexes (or, without `write`, returns the folders whose index is stale). With `write`, the features' statuses are set
 * from their rows first.
 */
export function makeIndexes(root = ROOT, write = false) {
  if (write) for (const { id, status } of writeStatuses(root)) console.log(`index: ${id} is ${status}, as its requirement rows say`);
  const { records } = loadRecords(root);
  const stale = [];
  for (const [kind, spec] of Object.entries(KINDS)) {
    const readme = join(root, spec.dir, "README.md");
    if (!existsSync(readme)) continue;
    const current = readFileSync(readme, "utf8");
    const span = markerSpan(current, kind);
    if (!span) throw new Error(`${spec.dir}/README.md has no <!-- records:${kind}:start --> and <!-- records:${kind}:end --> markers`);
    const made = indexRegion(kind)(records);
    if (current.slice(span.from, span.to) === made) continue;
    stale.push(spec.dir);
    if (write) writeFileSync(readme, current.slice(0, span.from) + made + current.slice(span.to));
  }
  return stale;
}

// ---------------------------------------------------------------- new record

/** Makes the next record of a kind from its template; returns its path. */
export function newRecord(kind, title, root = ROOT, today = new Date().toISOString().slice(0, 10)) {
  const spec = KINDS[kind];
  if (!spec) throw new Error(`unknown kind "${kind}" (one of ${Object.keys(KINDS).join(", ")})`);
  if (!title?.trim()) throw new Error("a record needs a title");
  const dir = join(root, spec.dir);
  const template = join(dir, "template.md");
  if (!existsSync(template)) throw new Error(`${spec.dir}/template.md is missing`);
  const { records } = loadRecords(root);
  const number = Math.max(spec.prefix === "ADR" ? -1 : 0, ...records.filter((record) => record.kind === kind).map((record) => record.number)) + 1;
  const id = `${spec.prefix}-${String(number).padStart(spec.digits, "0")}`;
  const file = join(dir, `${id}.md`);
  if (existsSync(file)) throw new Error(`${spec.dir}/${id}.md already exists`);

  // only the id, the title and the dates are filled; the notes in the body stay for the writer to delete
  const out = readFileSync(template, "utf8")
    .split("\n")
    .map((line, index, lines) => {
      const inFront = lines.slice(0, index).filter((previous) => previous.trim() === "---").length === 1;
      if (inFront && /^id:/.test(line)) return `id: ${id}`;
      if (inFront && /^title:/.test(line)) return `title: ${JSON.stringify(title.trim())}`;
      if (inFront && /^(date|found-on):.*YYYY-MM-DD/.test(line)) return line.replace("YYYY-MM-DD", today);
      if (new RegExp(`^# ${spec.prefix}-N+:`).test(line)) return `# ${id}: ${title.trim()}`;
      return line;
    })
    .join("\n");
  mkdirSync(dir, { recursive: true });
  writeFileSync(file, out);
  return `${spec.dir}/${id}.md`;
}

// ---------------------------------------------------------------- lint (advisory)

const EARS_START = /^(while|when|if|where)\b/i;

/** Advisory findings on a record's prose, as lines `path:line: what`. See docs/guide/writing.md. */
export function lintText(path, body, firstLine = 1) {
  const findings = [];
  let fence = false;
  let section = "";
  body.split("\n").forEach((raw, index) => {
    const line = raw.trim();
    const at = `${path}:${firstLine + index}`;
    if (line.startsWith("```")) {
      fence = !fence;
      return;
    }
    if (fence) return;
    const heading = /^#{1,6}\s+(.*)$/.exec(line);
    if (heading) {
      section = heading[1];
      return;
    }
    // a requirement: a table row `| R1 | ... | Status |`
    const requirement = /^\|\s*(R\d+)\s*\|(.*)\|\s*[^|]*\|$/.exec(line);
    if (requirement) {
      const sentence = requirement[2].trim();
      if (/<[^>]+>/.test(sentence)) return;
      if (!/\bshall\b/i.test(sentence)) findings.push(`${at}: requirement ${requirement[1]} has no "shall" (EARS)`);
      if (EARS_START.test(sentence) && !sentence.includes(",")) findings.push(`${at}: requirement ${requirement[1]}: a comma must close the trigger or state (EARS)`);
      if (/^if\b/i.test(sentence) && !/,\s*then\b/i.test(sentence)) findings.push(`${at}: requirement ${requirement[1]}: "If ..." takes ", then ..." (EARS)`);
      return;
    }
    if (line === "" || line.startsWith("|") || line.startsWith("<!--") || line.startsWith(">")) return;
    const stepsSection = /\b(steps|how to|procedure|runbook|run it|trying it)\b/i.test(section);
    const item = /^(?:\d+\.|[-*])\s+(.*)$/.exec(line);
    const prose = (item ? item[1] : line).replace(/`[^`]*`/g, "x").replace(/\([^)]*\)/g, "x").replace(/\[([^\]]*)\]\([^)]*\)/g, "$1");
    if (stepsSection && item) {
      const words = prose.split(/\s+/).filter(Boolean).length;
      if (words > 20) findings.push(`${at}: a step is ${words} words; at most 20`);
      if (prose.includes(";")) findings.push(`${at}: a step holds a semicolon`);
      if (/\b(shall|should|may)\b/i.test(prose)) findings.push(`${at}: a step uses shall, should or may; use must or can`);
      return;
    }
    for (const sentence of prose.split(/(?<=[.!?])\s+/)) {
      const words = sentence.split(/\s+/).filter(Boolean).length;
      if (words > 40) findings.push(`${at}: a sentence is ${words} words; at most 40`);
    }
    if ((prose.match(/;/g) ?? []).length > 2) findings.push(`${at}: three or more semicolons in one line: use a list`);
  });
  return findings;
}

/** Lints the records that are not accepted ADRs or research (those are kept as they were decided and found). */
export function lintRecords(root = ROOT, only = []) {
  if (overriddenRules(root).has("doc.writing-standard")) return [];
  const { records } = loadRecords(root);
  const findings = [];
  for (const record of records) {
    if (record.kind === "res") continue;
    if (record.kind === "adr" && String(record.data.status ?? "").startsWith("Accepted")) continue;
    if (only.length && !only.some((path) => record.path.endsWith(path))) continue;
    findings.push(...lintText(record.path, record.body, 1));
  }
  return findings;
}

// ---------------------------------------------------------------- main

function main(argv) {
  const [command, ...rest] = argv;
  try {
    if (command === "check") {
      const note = uncheckedCommits();
      if (note) console.log(note);
      reportFound("records", findRecordProblems(), ROOT);
    } else if (command === "index") {
      const write = rest.includes("--write");
      const stale = makeIndexes(ROOT, write);
      if (write) console.log(stale.length ? `index: made again in ${stale.join(", ")}` : "index: already current");
      else if (stale.length) {
        console.error(`index: stale in ${stale.join(", ")}; run "node tools/records.mjs index --write"`);
        process.exitCode = 1;
      } else console.log("index: current");
    } else if (command === "new") {
      const [kind, ...title] = rest;
      const path = newRecord(kind, title.join(" "));
      makeIndexes(ROOT, true);
      console.log(`${path} made; write it, then run "node tools/records.mjs index --write"`);
    } else if (command === "lint") {
      const findings = lintRecords(ROOT, rest);
      for (const finding of findings) console.log(finding);
      console.log(`lint (advisory): ${findings.length} finding${findings.length === 1 ? "" : "s"} in ${basename(ROOT)}`);
    } else {
      console.error('usage: records.mjs check | index [--write] | new <adr|feat|bug|res|tst> "<title>" | lint [paths]');
      process.exitCode = 2;
    }
  } catch (error) {
    console.error(`records: ${error.message}`);
    process.exitCode = 1;
  }
}

if (process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url) main(process.argv.slice(2));
