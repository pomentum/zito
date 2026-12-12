# zito research

The evidence behind the decisions in [`docs/adrs/`](../adrs/README.md). Each report answers one question from public sources or a
local experiment, and labels each claim as the [development guide](../guide/rules.md#evidence-labels) says ([V-web], [V-code],
[V-exp], [V-api], [Inf]). A report's findings are kept as they were found. A later decision that changes its conclusion says so in
the ADR, and in a note at the top of the report. A new report is written as [writing.md](../guide/writing.md) says from its first
draft.

Research cites **public sources** only. Nothing from private, client or confidential material enters a report.

How to add one: `node tools/records.mjs new res "The question"`, which copies [`template.md`](template.md) to `RES-NNNN.md` with the
next free number. Give it a `folder` (the topic it answers a question of) and the ADR parts it `informs`, then run
`node tools/records.mjs index --write`.

<!-- records:res:start -->
<!-- Made by `node tools/records.mjs index --write` from each report's front matter: change those, not this table. -->

| Report | Folder | Summary | ADRs it informs |
|---|---|---|---|

<!-- records:res:end -->
