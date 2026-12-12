<!-- Copy this file to <component>/DEVELOPMENT.md, fill every part, and delete these notes.
     A component's DEVELOPMENT.md says how to develop it: its layout, how it is built, its commands and rules. It never says what is
     built or not: that is its feature records' (docs/features/). Where something is not decided, write that, never a guess. -->

# Developing <name>

`<path>` is <what it is, in a line>. The rules for the whole repository are in
[`docs/guide/development.md`](../../docs/guide/development.md) (adjust the path to this folder's depth); this file holds what applies
to this component alone. What it does is in its [feature records](../../docs/features/README.md), and why it is built as it is is in the
ADRs it cites.

## How it is built

- **Language and runtime:** the language, its version and the ADR that chose them.
- **Layout:** what `src/` and `tests/` hold, folder by folder. Tests mirror `src/`.
- **Boundaries:** what this component may import, what may import it, and what it never does. Name the test that holds each.
- **Configuration:** where its settings come from, their defaults, and where a secret comes from (never a file in the repository).
- **Build output:** where it goes (ignored by git), and how the image or package is made, if there is one.

## Commands

From the repository root, or inside this folder:

```bash
# install, from the lock
# format and types
# test: all, then one file
# build
# run locally
```

Each of the format, type, test and build commands is also a step in [`tools/project-checks.mjs`](../../tools/project-checks.mjs), so
`node tools/check.mjs` runs it.

## Rules

Only the rules that hold for this component and no other, each with the test or check that holds it. A rule no check holds says
so, and says who watches it.

## Tests

- Where they are, how they are named, and which need a container or a service.
- A test of a requirement names it (`FEAT-NNNN R3`). A test of a defect fails without its fix.
- No real credentials, no fixed sleeps: see `docs/guide/rules.md` (Test and sandbox hygiene).

## Where to look

Point to the component's feature records by area. Do not map features to files here: that list goes out of step, and the feature
records' **Where in the code** holds it.
