# Overrides

This repository inherits its rules from the template: [rules.md](rules.md), [git.md](git.md) and [writing.md](writing.md), plus the
tools. They are identical in every repository and are never edited here. This page is the one way to depart from one of them.

**Where a rule differs, the row below wins.** An agent or a person reads the core guides first, then this page, and follows the
override where it names the rule.

## How to override a rule

1. Find the rule's id: the word in square brackets that starts the rule, for example `[git.branches]` in `git.md`.
2. Write an ADR that says why this repository departs from it, and have the owner accept it (`node tools/records.mjs new adr "..."`).
3. Add a row below: the rule id, the rule as it holds here, why, and the ADR.
4. Run `node tools/core.mjs check`. It fails for a row whose rule id is not a core rule, or whose ADR does not exist or is not
   `Accepted`. It lists the active overrides, so a reviewer sees each one.

Never edit a core file to change a rule: the check fails on a core file that differs from the template's, and the next sync would
undo the edit.

## What an override does to the checks

Each check of the core tags its problems with the id of the rule it holds. While an accepted override names a rule, the check stops
holding it, says so (`hygiene: [repo.lf-endings] is overridden by ADR-0004`), and goes on holding every other rule. The override's
text is then this repository's own rule, held by review and not by a program. The git hook that refuses a rebase lets one through,
and `pull.rebase` is left alone, while `[git.no-rebase]` is overridden.

An override that is not accepted holds nothing: the check still fails. A row that names no core rule, no ADR, or an ADR that does not
exist is itself reported.

## Active overrides

<!-- overrides:start -->
| Rule | Override | Why | ADR |
|---|---|---|---|
<!-- overrides:end -->
