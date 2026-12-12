# Contributing to zito

Thank you for helping. Bug reports, questions, documentation fixes and pull requests are welcome.

## Before you start

- **A security problem** goes through private reporting, never a public issue: see [SECURITY.md](SECURITY.md).
- **A bug or a feature request:** open an issue. For a larger change, open the issue first, so the design can be agreed before the
  code is written.
- **A change to the design** needs an architecture decision record first: read [docs/adrs/README.md](docs/adrs/README.md).

## Where the rules are

The rules for working on zito are written once, for people and coding agents alike:

| Changing | Read |
|---|---|
| Anything | [docs/guide/development.md](docs/guide/development.md): layout, stack, docs, test hygiene, privacy |
| Commits and branches | [docs/guide/git.md](docs/guide/git.md) |
| A decision | [docs/adrs/README.md](docs/adrs/README.md) |
| How a doc is written | [docs/guide/writing.md](docs/guide/writing.md) |

[AGENTS.md](AGENTS.md) sums up the hard rules for coding agents.

## A pull request

1. Fork the repository and branch from `main`, then run `node tools/install-hooks.mjs` once in your clone. To bring the branch up to
   date, merge `main` into it. Never rebase: no `git rebase`, no `git pull --rebase`, no interactive history editing. A hook refuses
   it.
2. Make the change with its tests and its docs. A change is done when its docs are: the [changelog](CHANGELOG.md) under
   `## Unreleased`, and the other files [docs/guide/rules.md, Docs discipline](docs/guide/rules.md#docs-discipline) lists.
3. Run `node tools/check.mjs`. It is what CI runs.
4. Write commit messages as [conventional commits](https://www.conventionalcommits.org/): `type(scope): summary`, lower case, no
   trailing period ([docs/guide/git.md](docs/guide/git.md) lists the types and scopes). A hook checks each message as you write it. A
   `fix` names its defect record, `(BUG-NNNN)`.
5. Open the pull request. It is merged once a second person approves it.

## Data and privacy

Code, tests, fixtures, commit messages and docs use neutral data only (`acme`, `demo`): no names of customers or projects, no real
hosts, addresses or local paths, and never a password, key or token
([docs/guide/rules.md, Privacy and provenance](docs/guide/rules.md#privacy-and-provenance)).

## Licence

By contributing, you agree that your contribution is licensed as the rest of the repository is: [`LICENSE`](LICENSE) names the main licence, and [`REUSE.toml`](REUSE.toml) says which
licence covers which path.
