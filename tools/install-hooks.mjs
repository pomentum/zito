// Turns on the repository's git hooks and the git settings its rules need. Run it once in every clone.
//   node tools/install-hooks.mjs           set core.hooksPath to tools/hooks and pull.rebase to false
//   node tools/install-hooks.mjs --check   change nothing; exit 1 when a clone is not set up
// The hooks are in tools/hooks/ (versioned, Node scripts). `pre-rebase` refuses every rebase, and
// `commit-msg` checks each message as it is written (docs/guide/git.md). Settings are
// written to this clone's own config, never to the user's global one.
import { chmodSync, readdirSync } from "node:fs";
import { join, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { ROOT, git, isGitRepo } from "./lib/lib.mjs";
import { overriddenRules } from "./lib/overrides.mjs";

/** What a clone must have set: `[key, value]`. */
export const SETTINGS = [
  ["core.hooksPath", "tools/hooks"],
  ["pull.rebase", "false"],
];

const HOOKS = join("tools", "hooks");

function read(key, root) {
  try {
    return git(["config", "--local", "--get", key], root).trim();
  } catch {
    return undefined;
  }
}

/** What this clone must have set. `pull.rebase` belongs to the rule [git.no-rebase]: an accepted override of it leaves the setting alone. */
export function settingsFor(root = ROOT) {
  const overridden = overriddenRules(root);
  return SETTINGS.filter(([key]) => !(key === "pull.rebase" && overridden.has("git.no-rebase")));
}

/** The settings a clone lacks: `[key, wanted, found]`. */
export function missingSettings(root = ROOT) {
  return settingsFor(root).flatMap(([key, wanted]) => {
    const found = read(key, root);
    return found === wanted ? [] : [[key, wanted, found]];
  });
}

/** Sets the settings and marks each hook executable (in the file system, and in the index where git keeps the mode). */
export function install(root = ROOT) {
  for (const [key, value] of settingsFor(root)) git(["config", "--local", key, value], root);
  const hooks = readdirSync(join(root, HOOKS));
  for (const hook of hooks) {
    const path = join(HOOKS, hook).split("\\").join("/");
    try {
      chmodSync(join(root, path), 0o755);
    } catch {
      // Windows keeps no mode: the index below carries it
    }
    git(["update-index", "--add", "--chmod=+x", "--", path], root);
  }
  return hooks;
}

function main(argv) {
  if (!isGitRepo(ROOT)) {
    console.error("install-hooks: this folder is not a git repository; run `git init` first");
    process.exitCode = 1;
    return;
  }
  if (argv.includes("--check")) {
    const missing = missingSettings();
    for (const [key, wanted, found] of missing) console.error(`install-hooks: ${key} is ${found ?? "not set"}, it must be ${wanted}`);
    if (missing.length) {
      console.error("install-hooks: run `node tools/install-hooks.mjs`");
      process.exitCode = 1;
    } else console.log("install-hooks: set up");
    return;
  }
  const hooks = install();
  console.log(`install-hooks: hooks in ${HOOKS}/ are on (${hooks.join(", ")}); pull.rebase is false.`);
  console.log("install-hooks: the hooks are marked executable in git's index, so they stay executable on Linux and macOS.");
}

if (process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url) main(process.argv.slice(2));
