---
id: BUG-NNNN
title: "<title>"
status: Open
disposition: defect
type: function
severity: minor
found-on: YYYY-MM-DD
found-in: <the version or commit it was found on>
found-by: unit test
phase: before release
feature: FEAT-NNNN
requirement: R1
components: []
introduced: <the commit, when known>
fixed: <the commit>
shown-by: []
---

# BUG-NNNN: <title>

Copy this file with `node tools/records.mjs new bug "What goes wrong"`. Choose the values:

- `status`: Open, Fixed or Not fixed.
- `disposition`: defect, `duplicate of BUG-NNNN`, not a defect, or cannot reproduce.
- `type`: function, data, security, interface, performance or documentation.
- `severity`: critical, major or minor.
- `found-by`: unit test, suite, trial, review, measurement or a person using it.
- `phase`: before release or in use.

Once `status` is Fixed, `fixed` names the commit that fixed it. `shown-by` then gives the paths of the files that prove the fix, a
test as a rule (`[tests/greet.test.mjs]`). `introduced` and `fixed` are hashes of commits. A commit cannot hold its own hash: commit
the fix with this record Open, then set `status` and `fixed` in the next commit.

A field of your own starts with `x-`. Once `status` leaves Open, no field may hold the `<...>` or `NNNN` text of this template:
write it, or delete the field. Delete these notes from the copy.

## What happens

What the project does, as seen, with its evidence label.

## What should happen

The requirement of the feature it breaks, quoted, or why the behaviour is wrong when no requirement says it.

## Steps

The steps that make it happen, one instruction a step, in the imperative ([writing.md](../../docs/guide/writing.md)). For a security
defect, leave the steps out until you release the fix, and say so here.

1. Start ...
2. Send ...
3. Read ...

## Cause

Where in the code, and why.

## Fix

The change, its commit, and the test that fails without it.
