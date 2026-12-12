# zito features

A feature record says what is built: what a feature does, its requirements and their status, where it is in the code, and what shows
it. It is the only place that says what is built. An ADR says why, a guide says how to work.

How to add one: `node tools/records.mjs new feat "Title"`, which copies [`template.md`](template.md) to `FEAT-NNNN.md` with the next
free number. Write its requirements in EARS ([writing.md](../guide/writing.md)), then run `node tools/records.mjs index --write`,
which makes the table below. A change to what a feature does changes its record **in the same commit**.

**Status:** `Built` (every requirement built and shown), `Partly` (some are), `Planned` (none is). A requirement has its own status
in its row, and the feature's follows from the rows: `index --write` sets it. A `Built` requirement is named by a test or shown in
**Shown by** ([rules.md](../guide/rules.md#records)).

**Naming the area:** `area` groups the table (a user-facing area, such as "Sign-in" or "Billing"). Keep a handful of areas.

<!-- records:feat:start -->
<!-- Made by `node tools/records.mjs index --write` from each feature's front matter and requirement rows, and the defects' front matter: change those, not this table. -->

| Feature | Area | Status | Built | Open defects | Decided by |
|---|---|---|---|---|---|
| [FEAT-0001](FEAT-0001.md) Soulseek client library | Client | Partly | 36/40 | [BUG-0004](../bugs/BUG-0004.md), [BUG-0005](../bugs/BUG-0005.md), [BUG-0006](../bugs/BUG-0006.md) | [ADR-0001](../adrs/ADR-0001.md), [ADR-0002](../adrs/ADR-0002.md), [ADR-0003](../adrs/ADR-0003.md), [ADR-0004](../adrs/ADR-0004.md), [ADR-0005](../adrs/ADR-0005.md), [ADR-0006](../adrs/ADR-0006.md) |

<!-- records:feat:end -->
