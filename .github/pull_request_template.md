## What and why

<!-- What this changes, and the problem it solves. Link the issue, the ADR it follows, and the record (FEAT or BUG) it changes. -->

## How it was checked

<!-- The tests and checks you ran, or the manual check. For a claim about behaviour, say whether it is verified (test, experiment,
source) or inferred. -->

## Checklist

- [ ] `node tools/check.mjs` passes, with tests for the change
- [ ] The docs the change touches are in this change (`docs/guide/rules.md`, Docs discipline): guides, `DEVELOPMENT.md`, `CHANGELOG.md`
- [ ] A design change has an ADR in `docs/adrs/` first; an ADR moves to Accepted only with evidence
- [ ] A change to what a feature does changes its `FEAT` record; a defect fix names its `BUG` record
- [ ] A dependency added has its row in `THIRD_PARTY_NOTICES.md`
- [ ] No secrets, keys, tokens, real hosts or local paths; neutral data only
- [ ] Commits are conventional, authored by the owner, with no AI attribution trailer
