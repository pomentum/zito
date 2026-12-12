---
id: ADR-NNNN
title: "<title>"
summary: "<The decision in a line: its row in the index>"
date: YYYY-MM-DD
deciders: <who signs off>
status: Proposed
---

# ADR-NNNN: <title>

Copy this file with `node tools/records.mjs new adr "Title"`. Its facts are front matter fields:

- `date`, the day it was decided, and `updated` when its status or decision changes later;
- `deciders`, in a few words;
- `status`: Proposed, Accepted, Deprecated or `Superseded by ADR-XXXX`. For an ADR with parts, replace `status` with a `parts` map
  (`A: Proposed`, `B: Proposed` on lines of their own, indented) and keep a table of the parts under the title;
- `supersedes`, `amends`, `builds-on`, `refines` and `relates-to`, each a list of ADR ids, when they apply.

Never write `amended-by` or `superseded-by` by hand. An accepted ADR changes only its status, its `updated` date and its relations.
A field of your own starts with `x-`. Once the ADR leaves Proposed, no field or Evidence row may hold the `<...>` text of this
template.

Write it as [writing.md](../guide/writing.md) says from the first draft: one point a sentence, at most 40 words, a list where items
would chain by semicolons, the project's own terms. Leave out a section with nothing to hold. Delete these notes from the copy.

## Relations

What it amends, supersedes or builds on, and how: which parts, and why. Each ADR named here is in the front matter too.

## History

The owner's words when deciding (`**The owner, YYYY-MM-DD:** ...`), and dated notes added later ("Stripe added 2026-11-01: ...").

## Evidence

One source a row: never a source inside a sentence of another. A path or a record's id named here must exist. Label each ([V-web], [V-code], [V-exp], [V-api], [Inf]).

| What | Where | Label |
|---|---|---|
| <A test, a measurement or a research report that backs it> | <Its path, or its record's id> | [V-exp] |

## Context

What situation forces a decision? Which constraints and facts matter? Label measured facts, vendor claims and inferences.

## Decision

The choice, stated so someone can check whether the code follows it. With parts, a `###` heading each (`### A. The first part`).

## Options considered

| Option | For | Against |
|---|---|---|
| A | | |
| B | | |

## Consequences

- Easier:
- Harder:
- Revisit when:

## Action items

- [ ] ...
