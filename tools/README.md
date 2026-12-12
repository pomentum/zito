# Tools

Scripts for the repository itself. They are Node (`.mjs`), so that they run the same on Windows, macOS and Linux, and need no
install: Node 22 or later and nothing else. Each is a file with a comment at its top that says what it does.

| Script | What it does |
|---|---|
| [`check.mjs`](check.mjs) | **The one list of checks.** Runs the hygiene rules, the records and the project's steps; a workstation and CI run the same |
| [`core.mjs`](core.mjs) | The inherited core: `check` (core files unedited, overrides valid), `status` and `sync --from <template>` (take the template's changes in), `manifest --write` (template side: list the core files with hashes) |
| [`licence.mjs`](licence.mjs) | The licences, one per area, by the REUSE specification: `check` (every file covered by `REUSE.toml` or a header, every licence in use has its text in `LICENSES/`, none unused, `LICENSE` is the main one) and `summary` (which licence covers which area) |
| [`hygiene.mjs`](hygiene.mjs) | Rules a program holds: required files, no secret or private file tracked, LF line endings, no template placeholder left. It also checks that relative links resolve. `hygiene.mjs commits <range>` checks the commits of a branch |
| [`records.mjs`](records.mjs) | `check` the records, what they and the plan name, and the tests that name requirements, `index --write` their indexes and the features' statuses, `new <kind> "<title>"` a record from its template, `lint` the prose (advisory) |
| [`install-hooks.mjs`](install-hooks.mjs) | Once per clone: sets `core.hooksPath` to [`hooks/`](hooks/) (`pre-rebase` refuses every rebase, `commit-msg` checks each message) and `pull.rebase` to `false`. `--check` changes nothing |
| [`project-checks.mjs`](project-checks.mjs) | **Where the stack's checks go** (format, types, tests, build), once the stack is chosen, and which files are tests (`TEST_FILES`) |
| `init.mjs` | Template only: starts a repository from the template. It is removed from the new repository |
| [`lib/`](lib/) | What the scripts share: the root, git, the files a commit would hold, the front matter reader, and `overrides.mjs`, which every check uses to skip a rule an accepted override names |

## Rules for a tool

- Node `.mjs`, no dependency. A tool that needs one says so here and in `THIRD_PARTY_NOTICES.md`.
- A script's tests are in the template's `tests/`, with Node's own runner (`node --test tests/*.test.mjs`: a glob, because Node 24 takes a folder argument for a module). A repository made from the template has the tools and not their tests.
- A tool puts its output in `.dev/` (git ignores it), never in the tree.
- A tool that checks a rule prints one problem a line, `path: what is wrong`, and exits 1 when there is any.
- A tool tags each problem with the id of the core rule it holds (`{ rule, message }`) and reports through `lib/overrides.mjs`, so an
  accepted override of that rule stops the check. A rule id a tool uses must be one of the core guides': a test checks it.
- A rule a tool holds is written in a guide first. Add the check to `check.mjs`'s list, never only to CI.
- Put a script in a folder of its purpose when there are several of one kind (`generate/`, `ops/`, `dev/`, `tests/`), and import what
  scripts share from `lib/`.
