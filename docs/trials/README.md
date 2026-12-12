# zito trials

A trial is a use case the project sets out to cover: something it must be able to do, and how that is shown. It is not an
organisation or a customer: none stands behind the work. Work is taken on when a trial needs it, and a trial is shown by a test, a
run or a demonstration, never by a claim.

How to add one: `node tools/records.mjs new tst "The use case"`, which copies [`template.md`](template.md) to `TST-NNNNN.md` with the
next free code (five digits). Write its target in the project's terms, then run `node tools/records.mjs index --write`.

**Status:** `Target` (set out, not shown), `In progress`, or `Covered` (shown, with what shows it).

<!-- records:tst:start -->
<!-- Made by `node tools/records.mjs index --write` from each trial's front matter: change those, not this table. -->

| Trial | Use case | Status |
|---|---|---|

<!-- records:tst:end -->
