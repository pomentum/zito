// The repository's hygiene rules, held by a program (docs/guide/rules.md: Repository files, Line endings, Privacy and provenance, Local
// working material, Releases keys and secrets; docs/guide/git.md). Each problem carries the id of the rule it holds, so an accepted
// override of that rule stops the check (docs/guide/rules.md, Checks).
//   node tools/hygiene.mjs                  the files git holds or would add
//   node tools/hygiene.mjs commits <range>   the commits of a range, as `git log` takes one (main..HEAD), and the branch's name
//   node tools/hygiene.mjs message <file>    the message being written, for tools/hooks/commit-msg: the same checks as `commits`
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { join, posix, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { ROOT, everExisted, git, isGitRepo, isShallow, pathIndex, readText, repoFiles, report } from "./lib/lib.mjs";
import { judge, overriddenRules, reportFound } from "./lib/overrides.mjs";
import { KINDS } from "./records.mjs";

/** Files every repository has [repo.required-files]. */
export const REQUIRED = [
  "README.md",
  "AGENTS.md",
  "CLAUDE.md",
  "LICENSE",
  "NOTICE",
  "THIRD_PARTY_NOTICES.md",
  "REUSE.toml",
  "docs/guide/development.md",
  "docs/guide/rules.md",
  "docs/guide/overrides.md",
  "docs/guide/git.md",
];

/** A secret or a credentials file: never committed. An `.example` file is the one exception. */
const SECRET = /(_cred\.json$|\.(pem|key|p12|pfx)$|(^|\/)\.env(\.[^/]*)?$|(^|\/)secrets\/)/;
const SECRET_OK = /(\.example(\.[a-z]+)?$|(^|\/)\.gitkeep$|(^|\/)\.env\.example$)/;
/** Local material, never committed. */
const PRIVATE = /(^|\/)(docs\/design|\.dev)\//;
const PLACEHOLDER = /\{\{(name|description|holder|remote|contact|owners|license|year|date)\}\}/;
/** "section 3" beside a guide's name, or anywhere in a guide: sections move, so a rule is cited by its id and a section by its heading. */
const BY_NUMBER_NEAR_GUIDE = /\b(?:rules|development|git|writing|overrides|vocabulary)\.md\b[^\n]*?\bsections? \d/i;
const BY_NUMBER_IN_GUIDE = /\bsections? \d+\b/i;
/** Where a "section N" is somebody else's: external evidence and the tests that hold examples of it. */
const BY_NUMBER_EXEMPT = /^(docs\/(adrs|research)\/|tests\/)/;

/** Where a Markdown file is not rewritten once written: an accepted decision, and research as it was found. */
const NOT_REWRITTEN = /^docs\/(adrs\/ADR-\d+|research\/.+)\.md$/;
/** A link's target: inline `[text](target)`, or a reference's `[name]: target`. */
const LINKS = [/\]\(\s*<?([^)\s>]+)>?[^)]*\)/g, /^\s*\[[^\]^]+\]:\s+<?([^\s>]+)/g];

/**
 * The relative links of a Markdown file that point to nothing [doc.links-resolve]. A link out of the repository is the host's, and a
 * target with a placeholder is a template's. In a file that is not rewritten, a path that history had is enough.
 */
function linkProblems(root, file, content, paths) {
  const found = [];
  let fence = false;
  content.split("\n").forEach((line, index) => {
    if (/^\s*(```|~~~)/.test(line)) fence = !fence;
    if (fence) return;
    const prose = line.replace(/`[^`]*`/g, "``");
    for (const [, written] of LINKS.flatMap((pattern) => [...prose.matchAll(pattern)])) {
      if (/^([a-z][a-z0-9+.-]*:|#|\/\/)/i.test(written) || /[<>*]|\{\{/.test(written)) continue;
      let target = written.replace(/[#?].*$/, "");
      try {
        target = decodeURIComponent(target);
      } catch {
        // a stray %: read it as written
      }
      if (target === "") continue;
      const path = posix.normalize(target.startsWith("/") ? `.${target}` : posix.join(posix.dirname(file), target)).replace(/\/$/, "");
      if (path === ".." || path.startsWith("../") || paths.has(path)) continue;
      if (NOT_REWRITTEN.test(file) && (isShallow(root) || everExisted(root, path))) continue;
      found.push({ rule: "doc.links-resolve", message: `${file}:${index + 1}: the link "${written}" points to nothing git holds` });
    }
  });
  return found;
}

/** Where a repository lists the names it must not carry. Under .dev, so git never takes it. */
const NAMES_FILE = ".dev/private-names.txt";

/**
 * The names this repository must not carry [priv.no-private-names], from .dev/private-names.txt and from PRIVATE_NAMES (a CI secret):
 * one a line or separated by commas, a line starting with # being a comment. They are never written to a tracked file.
 */
export function privateNames(root = ROOT, env = process.env) {
  const path = join(root, NAMES_FILE);
  const lines = `${env.PRIVATE_NAMES ?? ""}\n${existsSync(path) ? readFileSync(path, "utf8") : ""}`.split(/\r?\n/);
  const names = lines.filter((line) => !line.trim().startsWith("#")).flatMap((line) => line.split(",")).map((name) => name.trim());
  return [...new Set(names.filter(Boolean))];
}

/** Matches any listed name as a word of its own, whatever its case; undefined when none is listed. */
function namePattern(names) {
  if (names.length === 0) return undefined;
  const escaped = names.map((name) => name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
  return new RegExp(`(?<![A-Za-z0-9])(?:${escaped.join("|")})(?![A-Za-z0-9])`, "i");
}

/** What is wrong in the working tree, as `{ rule, message }`. `files` defaults to what git holds or would add. */
export function findFileProblems(root = ROOT, files = repoFiles(root), env = process.env) {
  const found = [];
  const names = namePattern(privateNames(root, env));
  // the message never repeats the name: a log may be read by people the name is kept from
  const named = (where) => found.push({ rule: "priv.no-private-names", message: `${where} holds a name that must not appear here (${NAMES_FILE})` });
  for (const file of REQUIRED) {
    const path = join(root, file);
    if (!existsSync(path) || readText(root, file)?.trim() === "") {
      found.push({ rule: "repo.required-files", message: `${file}: a required file is missing or empty` });
    }
  }
  // when init.mjs is still here, the repository is the template itself, and its placeholders are meant to be there
  const initialised = !existsSync(join(root, "tools", "init.mjs"));
  const paths = pathIndex(repoFiles(root));
  for (const file of files) {
    if (SECRET.test(file) && !SECRET_OK.test(file)) {
      found.push({ rule: "sec.no-secrets", message: `${file}: a secret or credentials file is tracked (or about to be); keep it out of git` });
    }
    if (PRIVATE.test(file)) {
      found.push({ rule: "repo.local-material", message: `${file}: local working material is never committed (docs/guide/rules.md, Local working material)` });
    }
    if (names?.test(file)) named(`${file}: its path`);
    const content = readText(root, file);
    if (content === undefined) continue;
    if (names) {
      content.split("\n").forEach((line, index) => {
        if (names.test(line)) named(`${file}:${index + 1}:`);
      });
    }
    if (file.endsWith(".md")) found.push(...linkProblems(root, file, content, paths));
    if (file.endsWith(".ps1")) continue; // PowerShell scripts keep CRLF
    if (content.includes("\r\n")) found.push({ rule: "repo.lf-endings", message: `${file}: CRLF line endings; the repository is LF (.gitattributes)` });
    if (initialised && !/^(tools|tests)\//.test(file) && PLACEHOLDER.test(content)) {
      found.push({ message: `${file}: a template placeholder is left (${PLACEHOLDER.exec(content)[0]}); fill it` });
    }
    if (/\.(md|mjs|yml)$/.test(file) && !BY_NUMBER_EXEMPT.test(file)) {
      const inGuide = /^docs\/guide\/.*\.md$/.test(file);
      content.split("\n").forEach((line, index) => {
        if (BY_NUMBER_NEAR_GUIDE.test(line) || (inGuide && BY_NUMBER_IN_GUIDE.test(line))) {
          found.push({ rule: "doc.refer-by-name", message: `${file}:${index + 1}: a section is cited by number; cite a rule by its id and a section by its heading` });
        }
      });
    }
  }
  return found;
}

/** The problems of the working tree that stand: those of an overridden rule are left out. */
export function checkFiles(root = ROOT, files = repoFiles(root)) {
  return judge(root, findFileProblems(root, files)).problems;
}

/** Conventional commit: `type(scope): summary`, the summary not capitalised, no trailing period. */
const SUBJECT = /^(feat|fix|docs|test|perf|refactor|ci|chore)(\([a-z0-9][a-z0-9-]*\))?!?: (\S.*)$/;
const ATTRIBUTION = /(^|\n)\s*co-authored-by:|generated with \[?claude|🤖/i;

/** The hook that holds these checks. A commit made before a repository had it is not held to the records it names. */
const HOOK = "tools/hooks/commit-msg";

/** Whether git has the object a name such as `<commit>:<path>` (or `:<path>`, the index) stands for. */
function inGit(cwd, name) {
  try {
    git(["cat-file", "-e", name], cwd);
    return true;
  } catch {
    return false;
  }
}

/**
 * What is wrong with the records a message names: a fix without its defect [git.fix-names-bug], and a `Refs:` id that is no record
 * [rec.cite-ids]. `holds(path)` says whether the commit has the file. A kind whose folder is absent is not looked for.
 */
function namedRecordProblems(cwd, type, subject, body, holds) {
  const found = [];
  const used = (kind) => existsSync(join(cwd, KINDS[kind].dir));
  const missing = (id) => {
    const kind = Object.keys(KINDS).find((name) => id.startsWith(`${KINDS[name].prefix}-`));
    return used(kind) && !holds(`${KINDS[kind].dir}/${id}.md`);
  };
  if (type === "fix" && used("bug")) {
    const defects = subject.match(/\bBUG-\d{4}\b/g) ?? [];
    if (defects.length === 0) found.push({ rule: "git.fix-names-bug", message: `a fix names its defect, "fix(scope): ... (BUG-NNNN)": "${subject}"` });
    for (const id of defects) {
      if (missing(id)) found.push({ rule: "git.fix-names-bug", message: `names ${id}, and the commit has no ${KINDS.bug.dir}/${id}.md` });
    }
  }
  for (const [, line] of body.matchAll(/^Refs:(.*)$/gim)) {
    for (const [id] of line.matchAll(/\b(?:ADR|FEAT|BUG|RES|TST)-\d{4,5}\b/g)) {
      if (missing(id)) found.push({ rule: "rec.cite-ids", message: `"Refs:" names ${id}, and the commit has no record of it` });
    }
  }
  return found;
}

/**
 * What is wrong in one message, as `{ rule, message }`, each line starting with `label`. Without `holds`, the records it names are
 * not looked for.
 */
function messageProblems(cwd, label, subject, body, names, holds) {
  const found = [];
  const add = (rule, message) => found.push({ rule, message: `${label}: ${message}` });
  // a merge message is published too, so it is read for names before it is let through
  if (names?.test(`${subject}\n${body}`)) add("priv.no-private-names", `the message holds a name that must not appear here (${NAMES_FILE})`);
  if (/^Merge /.test(subject)) return found;
  const match = SUBJECT.exec(subject);
  if (!match) add("git.conventional", `"${subject}" is not "type(scope): summary" (types: feat, fix, docs, test, perf, refactor, ci, chore)`);
  else {
    if (/^[A-Z][a-z]/.test(match[3])) add("git.conventional", `the summary starts with a capital: "${subject}"`);
    if (match[3].endsWith(".")) add("git.conventional", `the summary ends with a period: "${subject}"`);
  }
  if (ATTRIBUTION.test(`${subject}\n${body}`)) add("git.owner-authors", "AI attribution in the message (docs/guide/git.md); remove the trailer");
  // the template keeps no records of its own: they would be copied into every repository made from it
  if (holds && !existsSync(join(cwd, "tools", "init.mjs"))) {
    for (const { rule, message } of namedRecordProblems(cwd, match?.[1], subject, body, holds)) add(rule, message);
  }
  return found;
}

/** The branch's own name, and a pull request's in CI, must not carry a listed name [priv.no-private-names]. */
function branchProblems(cwd, names, env) {
  if (!names) return [];
  const branches = [env.GITHUB_HEAD_REF];
  try {
    branches.push(git(["branch", "--show-current"], cwd).trim());
  } catch {
    // no git: no branch to read
  }
  if (!branches.some((branch) => branch && names.test(branch))) return [];
  return [{ rule: "priv.no-private-names", message: `the branch name holds a name that must not appear here (${NAMES_FILE})` }];
}

/** What is wrong in the commits of a range, and in the branch's name, as `{ rule, message }`. */
export function findCommitProblems(range, cwd = ROOT, env = process.env) {
  const names = namePattern(privateNames(cwd, env));
  const log = git(["log", "--no-color", "--format=%H%x1f%s%x1f%b%x1e", range], cwd);
  const found = branchProblems(cwd, names, env);
  for (const entry of log.split("\x1e")) {
    const [hash, subject, body = ""] = entry.replace(/^\n/, "").split("\x1f");
    if (!hash) continue;
    const holds = inGit(cwd, `${hash}:${HOOK}`) ? (path) => inGit(cwd, `${hash}:${path}`) : undefined;
    found.push(...messageProblems(cwd, hash.slice(0, 8), subject, body, names, holds));
  }
  return found;
}

/**
 * The message as git will keep it. When git opens an editor it drops the `#` lines and all under the scissors line; without one
 * (it then sets GIT_EDITOR to `:` for its hooks) the `#` lines stay in the commit, so they are read.
 */
function keptMessage(raw, cwd, env) {
  const text = raw.replace(/\r\n/g, "\n");
  if (env.GIT_EDITOR === ":") return text;
  const scissors = text.search(/^.{1,3} -+ >8 -+$/m);
  const above = scissors < 0 ? text : text.slice(0, scissors);
  return execFileSync("git", ["stripspace", "--strip-comments"], { cwd, input: above, encoding: "utf8" });
}

/** What is wrong in the message of the commit being made, read from the file git gives the commit-msg hook. */
export function findMessageProblems(file, cwd = ROOT, env = process.env) {
  const text = keptMessage(readFileSync(file, "utf8"), cwd, env).trim();
  if (text === "") return []; // git itself refuses an empty message
  const [first, ...rest] = text.split(/\n[ \t]*\n/);
  const subject = first.split("\n").map((line) => line.trim()).join(" ");
  const names = namePattern(privateNames(cwd, env));
  const holds = (path) => inGit(cwd, `:${path}`);
  return [...branchProblems(cwd, names, env), ...messageProblems(cwd, "this commit", subject, rest.join("\n\n"), names, holds)];
}

/** The problems of the commits in a range that stand: those of an overridden rule are left out. */
export function checkCommits(range, cwd = ROOT) {
  return judge(cwd, findCommitProblems(range, cwd)).problems;
}

/**
 * Says so when the guard of [priv.no-private-names] has nothing to guard with, so that a forgotten list, or a secret a fork's pull
 * request never receives, is seen rather than passed in silence. A line starting `note:` is shown by tools/check.mjs. A repository
 * that has no such names overrides the rule, which also silences this.
 */
function noteIfNothingListed(root = ROOT) {
  if (privateNames(root).length === 0 && !overriddenRules(root).has("priv.no-private-names")) {
    console.log(`note: no names listed (${NAMES_FILE} or PRIVATE_NAMES), so [priv.no-private-names] is not checked`);
  }
}

function main(argv) {
  const [command, range] = argv;
  if (command === "message" && range) {
    // a good message says nothing: this runs on every commit
    const found = findMessageProblems(resolve(range));
    if (found.length) reportFound("commit-msg", found, ROOT);
  } else if (command === "commits") {
    if (!range) {
      console.error("usage: hygiene.mjs commits <range>   for example main..HEAD");
      process.exitCode = 2;
      return;
    }
    if (!isGitRepo()) return report("commits", ["not a git repository"]);
    try {
      noteIfNothingListed();
      reportFound("commits", findCommitProblems(range), ROOT);
    } catch (error) {
      report("commits", [`git could not read the range "${range}": ${error.message.split("\n")[0]}`]);
    }
  } else if (command === undefined) {
    noteIfNothingListed();
    reportFound("hygiene", findFileProblems(), ROOT);
  } else {
    console.error("usage: hygiene.mjs | hygiene.mjs commits <range> | hygiene.mjs message <file>");
    process.exitCode = 2;
  }
}

if (process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url) main(process.argv.slice(2));
