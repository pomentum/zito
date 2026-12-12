// What the tools share: the repository's root, git, the files a commit would hold, and a few text helpers.
// Tools are Node (.mjs) so that they run the same on Windows, macOS and Linux (docs/guide/rules.md, Stack rules).
import { execFileSync } from "node:child_process";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, join, relative, sep } from "node:path";
import { fileURLToPath } from "node:url";

/** The repository's root: two folders above this file (tools/lib/). */
export const ROOT = join(dirname(fileURLToPath(import.meta.url)), "..", "..");

/** Runs git in the repository and returns its output; throws when git fails. */
export function git(args, cwd = ROOT) {
  return execFileSync("git", args, {
    cwd,
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
    maxBuffer: 1 << 28,
  });
}

/** Whether the repository's root is inside a git work tree. */
export function isGitRepo(cwd = ROOT) {
  try {
    return git(["rev-parse", "--is-inside-work-tree"], cwd).trim() === "true";
  } catch {
    return false;
  }
}

/** A folder's git commit (`-dirty` when its working tree differs from it), or `unknown` when it has none. */
export function commitOf(root = ROOT) {
  try {
    const head = git(["rev-parse", "HEAD"], root).trim();
    return `${head}${git(["status", "--porcelain"], root).trim() === "" ? "" : "-dirty"}`;
  } catch {
    return "unknown";
  }
}

const SKIP_DIRS =new Set([".git", "node_modules", ".dev"]);

function walk(dir, root = dir) {
  const files = [];
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    if (SKIP_DIRS.has(entry.name)) continue;
    const full = join(dir, entry.name);
    if (entry.isDirectory()) files.push(...walk(full, root));
    else files.push(relative(root, full).split(sep).join("/"));
  }
  return files;
}

/**
 * The files git holds or would add (tracked, or untracked and not ignored), as paths from the root with `/`.
 * Outside git it walks the folder, leaving out `.git`, `node_modules` and `.dev`.
 */
export function repoFiles(root = ROOT) {
  if (!isGitRepo(root)) return walk(root).sort();
  const out = git(["ls-files", "-z", "--cached", "--others", "--exclude-standard"], root);
  return [...new Set(out.split("\0").filter(Boolean))].filter((file) => existsSync(join(root, file))).sort();
}

/**
 * Every path git holds or would add, files and folders alike, spelled as git has them: what a link or a record can point to. A file
 * git ignores is not in it, since nobody else gets that file.
 */
export function pathIndex(files) {
  const paths = new Set(["."]);
  for (const file of files) {
    const parts = file.split("/");
    for (let end = 1; end <= parts.length; end++) paths.add(parts.slice(0, end).join("/"));
  }
  return paths;
}

/** Whether git has only part of the history, so what is not found in it may still have been there. */
export function isShallow(root = ROOT) {
  try {
    return git(["rev-parse", "--is-shallow-repository"], root).trim() === "true";
  } catch {
    return false;
  }
}

/** Whether any commit of any branch touched the path. */
export function everExisted(root, path) {
  try {
    return git(["log", "--all", "--format=%H", "-1", "--", path], root).trim() !== "";
  } catch {
    return false;
  }
}

const BINARY = /\.(png|jpe?g|gif|webp|ico|woff2?|ttf|otf|pdf|zip|gz|tgz|wasm|exe|dll|so|dylib|bin)$/i;

/** Reads a file as text, or returns undefined for a binary file (by extension, or a NUL byte in its first 8 KB). */
export function readText(root, file) {
  if (BINARY.test(file)) return undefined;
  const path = join(root, file);
  if (statSync(path).size > 5 * 1024 * 1024) return undefined;
  const buffer = readFileSync(path);
  if (buffer.subarray(0, 8192).includes(0)) return undefined;
  return buffer.toString("utf8");
}

/** A value that still holds a placeholder (`{{name}}`, `<title>`, `NNNN`, `YYYY-MM-DD`): a template, not a record. */
export function isPlaceholder(value) {
  return typeof value === "string" && (/\{\{[^}]*\}\}/.test(value) || /<[a-z][^>]*>/i.test(value) || /NNN|YYYY-MM-DD/.test(value));
}

/** Prints the problems, one a line, and sets the exit code; returns whether there were none. */
export function report(name, problems) {
  if (problems.length === 0) {
    console.log(`${name}: ok`);
    return true;
  }
  for (const problem of problems) console.error(`${name}: ${problem}`);
  console.error(`${name}: ${problems.length} problem${problems.length === 1 ? "" : "s"}`);
  process.exitCode = 1;
  return false;
}
