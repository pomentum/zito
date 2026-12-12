# AGENTS.md

Instructions for coding agents working on zito (the [agents.md](https://agents.md) convention).

**The rules are in [`docs/guide/rules.md`](docs/guide/rules.md), [`git.md`](docs/guide/git.md) and
[`writing.md`](docs/guide/writing.md)** (inherited from the template, the same in every repository), **in
[`development.md`](docs/guide/development.md)** (this repository's layout, stack and commands), and in the guide of the component
you change. They are the single source of truth; read them before changing anything. **Where
[`overrides.md`](docs/guide/overrides.md) names a rule, the override wins.** This file only repeats the hard rules and the commands.

| Changing | Read |
|---|---|
| Anything | [`docs/guide/rules.md`](docs/guide/rules.md): docs, records, test hygiene, privacy, secrets. Then [`development.md`](docs/guide/development.md): layout, stack |
| A rule that does not fit this repository | [`docs/guide/overrides.md`](docs/guide/overrides.md): an override needs an accepted ADR. Never edit a core file |
| A commit, a branch, a push | [`docs/guide/git.md`](docs/guide/git.md) |
| A design decision | [`docs/adrs/README.md`](docs/adrs/README.md): when an ADR is needed, its template, statuses |
| What a feature does | Its record in [`docs/features/`](docs/features/README.md): requirements in EARS, where in the code |
| A defect | [`docs/bugs/README.md`](docs/bugs/README.md): the record, its template, the fix commit's form |
| A claim about behaviour or risk | [`docs/research/README.md`](docs/research/README.md) and the evidence labels in `rules.md` (Evidence labels) |
| A use case the project must cover | [`docs/trials/README.md`](docs/trials/README.md) |
| How a doc is written | [`docs/guide/writing.md`](docs/guide/writing.md): requirements, steps, plain language |
| The words of the project | [`docs/guide/vocabulary.md`](docs/guide/vocabulary.md) |
| What to do next | [`docs/adrs/priorities.md`](docs/adrs/priorities.md) |
| A component with a `DEVELOPMENT.md` | That file: its layout, commands and rules |

## Hard rules

- **Git, in [`docs/guide/git.md`](docs/guide/git.md):**
  - no AI attribution in commits;
  - no push, tag, release, deploy or merge without the owner's approval in the current turn;
  - merge, never rebase;
  - never commit secrets.
- **No customer or client data, and no private material.** Neutral fixtures only (`acme`, `demo`); research cites public sources
  only; use the project's own terms.
- **`docs/design/` is never committed**, and committed files do not link to it.
- **Design changes need an ADR first.** An ADR is `Proposed` until it has evidence; accepted ADRs are superseded, not rewritten.
- **Records, checked by `node tools/records.mjs check` in `node tools/check.mjs`:**
  - a defect gets a `BUG` record by its fix's commit, which names it (`fix(scope): ... (BUG-NNNN)`);
  - a change to what a feature does changes its `FEAT` record in the same commit;
  - a requirement is `Built` only when a test names it (`FEAT-NNNN R1`) or the record's Shown by shows it, and the feature's status
    follows its rows;
  - front matter holds only the kind's fields (your own start with `x-`), and no template text past the draft status;
  - every commit, file, requirement and record that a record or the plan names must exist, and a Fixed defect names its proof;
  - indexes are made from front matter (`node tools/records.mjs index --write`), never edited by hand;
  - text moved between records keeps every fact.

  What is built lives only in its record, never in a guide. [`priorities.md`](docs/adrs/priorities.md) only orders what is open.
- **Licences are stated per path** in `REUSE.toml`, each licence's text in `LICENSES/`, and `LICENSE` is the main one
  (`node tools/licence.mjs check`). Another licence for an area of our own work needs an ADR first; third-party code keeps its own.
- **Never edit a core file** (`rules.md`, `git.md`, `writing.md`, the record templates, `tools/`): a departure from a rule is a row in
  `docs/guide/overrides.md` backed by an accepted ADR. Cite a rule by its id and a section by its heading, never by number.
- **Keep `THIRD_PARTY_NOTICES.md` current:** a dependency added to the tree adds a row in the same commit; copyleft needs an ADR.
- **Label claims** as verified (web, code, experiment, API) or inferred. An estimate is not a measurement.
- **Pin everything:** exact versions, lock files, installs from the lock, CI actions by commit.
- **One list of checks:** `tools/check.mjs` is what a workstation and CI both run. Add a check there, never only to CI.
- **Hostile-input tests run only in sandboxed containers**, never on the development host. Test services bind `127.0.0.1`.
- **Docker test stacks run as their own compose project** (`-p zito-test`); check the project before `down -v`, never touch
  another project's volumes.

## Commands

```bash
node tools/install-hooks.mjs            # once per clone: turns on the git hooks (no rebase) and sets pull.rebase to false
node tools/check.mjs                    # every check: hygiene, records, then the project's (tools/project-checks.mjs)
node tools/records.mjs check            # the records only
node tools/records.mjs index --write    # make the indexes again after changing a record's front matter
node tools/records.mjs new adr "Title"  # a new record from its template (adr, feat, bug, res, tst)
node tools/hygiene.mjs commits main..HEAD   # the commits of a branch, as the commit-msg hook checks each one
```

The project's own commands (install, build, test, run) are in `docs/guide/development.md` (Stack and environment) and each component's
`DEVELOPMENT.md`.
