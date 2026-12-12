---
id: FEAT-NNNN
title: "<title>"
status: Planned
area: <one area of the project (Sign-in, Billing, Deploys ...)>
components: []
decided-by: []
trials: []
guide: docs/guide/<page>.md#<section>
---

# FEAT-NNNN: <title>

Copy this file with `node tools/records.mjs new feat "Title"`. In the front matter, `status` is Built, Partly or Planned,
`components` and `trials` are lists, and `decided-by` lists the ADRs (`[ADR-0003, ADR-0007]`). A field of your own starts with `x-`.

`status` follows the requirement rows: change the rows, then run `node tools/records.mjs index --write`, which sets it. Once it
leaves Planned, no field or row may hold the `<...>` text of this template: write it, or delete the field. Delete these notes from
the copy.

## What it does

One paragraph in plain language: who uses it, for what, and what they get. No history and no reasons: those are in the ADRs it
names.

## Requirements

One requirement a row, in EARS ([writing.md](../../docs/guide/writing.md)), each with an id of its own. A test of a requirement
names it (`FEAT-NNNN R1`, or `FEAT-NNNN R1, R2`). A row is Built only when a test names it, or a line of **Shown by** shows it.

| Id | Requirement | Status |
|---|---|---|
| R1 | When a person with write access <does X>, the system shall <do Y>. | Planned |
| R2 | While <a state>, the system shall <respond>. | Planned |
| R3 | If <a failure>, then the system shall <answer>. | Planned |

## Where in the code

Where it starts, and the files that do it and test it, each path in backticks. Once `status` leaves Planned, each must exist.

| Question | Look in |
|---|---|
| | |

## Not built yet

What the ADRs decide and the code does not do yet, each with the ADR part.

## Shown by

The tests, trials and measurements that show the requirements hold, each with its evidence label. A test that names its
requirement needs no line here. A requirement shown another way has a line that names it and the proof: a trial or a research report
by its id, or a file of the repository by its path in backticks.
