// The repository's overrides of core rules (docs/guide/overrides.md), read by every tool that holds a rule, so that a check stops
// holding a rule while an accepted override names it (docs/guide/rules.md, Checks). A tool tags each problem it finds with the id of
// the rule it holds, and `judge` drops the problems of an overridden rule and says which rules it skipped.
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { parseFrontMatter } from "./frontmatter.mjs";
import { ROOT, report } from "./lib.mjs";

/** The rows of the overrides table: `{ rule, override, why, adr }`. */
export function parseOverrides(root = ROOT) {
  const path = join(root, "docs", "guide", "overrides.md");
  if (!existsSync(path)) return [];
  const text = readFileSync(path, "utf8");
  const start = text.indexOf("<!-- overrides:start -->");
  const end = text.indexOf("<!-- overrides:end -->");
  if (start < 0 || end < start) return [];
  return text
    .slice(start, end)
    .split("\n")
    .filter((line) => line.startsWith("|"))
    .map((line) => line.replace(/^\||\|\s*$/g, "").split("|").map((cell) => cell.trim()))
    .filter((cells) => cells.length >= 4 && cells[0] !== "Rule" && !/^-+$/.test(cells[0]))
    .map(([rule, override, why, adr]) => ({ rule: rule.replace(/`/g, ""), override, why, adr }))
    .filter((row) => row.rule || row.override || row.why || row.adr);
}

/** Whether an ADR's front matter is accepted: its `status`, or every one of its `parts`. */
export function isAccepted(data) {
  if (typeof data.status === "string" && data.status !== "") return data.status.startsWith("Accepted");
  const parts = typeof data.parts === "object" && !Array.isArray(data.parts) ? Object.values(data.parts) : [];
  return parts.length > 0 && parts.every((status) => String(status).startsWith("Accepted"));
}

/** The overrides in force: a row whose ADR exists and the owner accepted. */
export function activeOverrides(root = ROOT) {
  const active = [];
  for (const row of parseOverrides(root)) {
    const adr = /\bADR-\d{4}\b/.exec(row.adr)?.[0];
    const path = adr && join(root, "docs", "adrs", `${adr}.md`);
    if (!path || !existsSync(path)) continue;
    const parsed = parseFrontMatter(readFileSync(path, "utf8"));
    if (parsed && isAccepted(parsed.data)) active.push({ ...row, adr });
  }
  return active;
}

/** The rule ids an accepted override names, each with its ADR. */
export function overriddenRules(root = ROOT) {
  return new Map(activeOverrides(root).map((row) => [row.rule, row.adr]));
}

/**
 * Splits what a tool found, `[{ rule, message }]`, into the problems that stand and the rules skipped by an override.
 * A problem with no `rule` is never skipped.
 */
export function judge(root, found) {
  const overridden = overriddenRules(root);
  const problems = [];
  const skipped = new Map();
  for (const { rule, message } of found) {
    if (rule && overridden.has(rule)) skipped.set(rule, overridden.get(rule));
    else problems.push(message);
  }
  return { problems, skipped };
}

/** Prints the rules a tool skipped because of an override, then its problems; sets the exit code. */
export function reportFound(name, found, root = ROOT) {
  const { problems, skipped } = judge(root, found);
  for (const [rule, adr] of skipped) console.log(`${name}: [${rule}] is overridden by ${adr}; its problems are not checked`);
  return report(name, problems);
}
