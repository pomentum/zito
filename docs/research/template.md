---
id: RES-NNNN
title: "<title>"
summary: "The question and the answer in a line: its row in the index"
date: YYYY-MM-DD
folder: the topic this question belongs to
informs: []
method: web | code | experiment | api
---

# RES-NNNN: <title>

Copy this file with `node tools/records.mjs new res "The question"`. `informs` lists the ADRs (`[ADR-0003, ADR-0007]`) the report
supports. Delete these notes from the copy.

## Question

One question, in a sentence.

## Method

How it was answered: the sources read (public ones only), the experiment run (where, on what, on which date and version).

## Findings

Each finding on its own line, with its evidence label: **[V-web]**, **[V-code]**, **[V-exp]**, **[V-api]** or **[Inf]**. Say what
was seen apart from what was guessed. An estimate is not a measurement.

## Conclusion

What the findings support, and what they do not. Name the decisions this report informs and what would change the conclusion.
