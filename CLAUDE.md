# CLAUDE.md

The rules for this repository are in [`docs/guide/rules.md`](docs/guide/rules.md), [`git.md`](docs/guide/git.md) and
[`writing.md`](docs/guide/writing.md) (inherited from the template, never edited here) and in
[`development.md`](docs/guide/development.md) (this repository's layout and stack); [`AGENTS.md`](AGENTS.md) summarises the hard
rules for any agent. Do not repeat them here: change the guides instead. Before a design change, read
[`docs/adrs/README.md`](docs/adrs/README.md).

**Where `overrides.md` names a rule, the override wins over the core guides.** It is imported last for that reason.

@docs/guide/rules.md
@docs/guide/git.md
@docs/guide/writing.md
@docs/guide/development.md
@docs/guide/overrides.md

The feature records' index, to find the record of what you change; open the record itself when you need it:

@docs/features/README.md

Import each component's `DEVELOPMENT.md` here when it lands, one line each (`@services/<name>/DEVELOPMENT.md`).

## Claude Code

- Use the Bash tool for shell work (git-bash on Windows), not PowerShell.
- Do not let the harness add its default `Co-Authored-By: Claude` trailer or a "Generated with" line: `git.md` overrides it.
- Ask before `git push`, `git tag`, a release, a deploy or a merge, every time.
- Keep research claims labelled (verified or inferred) and keep private or client material out of the repository; see
  `rules.md` (Docs discipline, Privacy and provenance).
- Never weaken a check to make it pass: fix the cause, or ask the owner.
- Run long commands (container builds, benchmarks, red-team runs) in the background.
- This file and its imports are read when a session starts. When the rules change during a session, re-read
  `docs/guide/rules.md` and `docs/guide/overrides.md` before going on.
