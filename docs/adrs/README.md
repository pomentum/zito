# zito architecture decisions

An ADR records one decision: why it was made, with its status and its evidence. How to add one:
`node tools/records.mjs new adr "Title"`, which copies [`template.md`](template.md) to `ADR-NNNN.md` with the next free number (the
file is named by its id alone; a merged or withdrawn number is not reused). Keep it `Proposed` until it has evidence
([ADR-0000](ADR-0000.md)), then `Accepted`. Write its `summary` and `status` (or `parts`) in the front matter, then run
`node tools/records.mjs index --write`, which makes the table below. `node tools/check.mjs` fails while the table and the front
matter differ.

**An ADR comes before the code** when a change alters an invariant, adds a public surface, changes the supported targets or reverses
an earlier decision. After its first review an ADR is never rewritten: a changed decision gets a new ADR that supersedes the old one.

**Statuses:** `Proposed` (no evidence yet), `Accepted` (backed by a test, a measurement or a research report), `Deprecated`, or
`Superseded by ADR-NNNN`. An ADR with parts (A, B, C ...) gives each part its own status.

What is built is in the [feature records](../features/README.md), named beside each ADR below. What to build next, in order:
[priorities](priorities.md).

<!-- records:adr:start -->
<!-- Made by `node tools/records.mjs index --write` from each ADR's front matter (summary, status or parts) and the features' (decided-by): change those, not this table. -->

| ADR | Decision | Status | Features |
|---|---|---|---|
| [ADR-0000](ADR-0000.md) | Record architecture decisions: one ADR a decision, Proposed until it has evidence, never rewritten once accepted | Accepted |  |
| [ADR-0001](ADR-0001.md) | zito is Go, with no dependency beyond the standard library. The code is in src/, the root package and the packages proto and share forward every name it exports, and every test is in tests/, the layout other Pomentum libraries use. | Accepted | [FEAT-0001](../features/FEAT-0001.md) |
| [ADR-0002](ADR-0002.md) | A peer never names a path of this machine. The client answers a search from an index of virtual names, gives a file only for an exact name of the index, and answers within fixed limits. | Accepted | [FEAT-0001](../features/FEAT-0001.md) |
| [ADR-0003](ADR-0003.md) | zito writes the Soulseek protocol on the standard library, checks its bytes against the layout the protocol gives, and gives the program a pacer and a keeper of searches so that it does not search more than a person needs. | Accepted | [FEAT-0001](../features/FEAT-0001.md) |
| [ADR-0004](ADR-0004.md) | CI reports test coverage, makes a CycloneDX SBOM and makes a CBOM from the code, scans for known vulnerabilities and for secrets, and keeps the files as artifacts of the run. | Accepted | [FEAT-0001](../features/FEAT-0001.md) |
| [ADR-0005](ADR-0005.md) | zito grows from the search side into the whole client: rooms, messages, users, browsing, file transfers, children in the distributed network, a kept connection and opt-in port mapping. A feature counts as supported only when a test and, where it can be, the real network show it. | Accepted | [FEAT-0001](../features/FEAT-0001.md) |
| [ADR-0006](ADR-0006.md) | zito can listen on a second port for obfuscated peer connections, announce it, and dial the obfuscated port of a peer that announces one. It is off unless the program asks, and it counts as supported only when a real client has shown it. | Accepted | [FEAT-0001](../features/FEAT-0001.md) |
| [ADR-0007](ADR-0007.md) | Pushing a tag vX.Y.Z runs release.yml, which checks the tag, the changelog and the green runs of the commit, then makes the GitHub release with its notes, the SBOM, the CBOM and the coverage report. | Proposed |  |

<!-- records:adr:end -->
