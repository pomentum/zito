# zito defects

A defect record says what went wrong: what happens, what should happen, the steps, the cause, and the fix with the test that fails
without it. It names the feature and the requirement it breaks, so defects can be counted against each feature. Its fields follow the
classification of software anomalies of IEEE 1044: its type apart from its severity, when and how it was found, and what it was
found to be.

**What counts as one defect:** one wrong behaviour with one cause. Two symptoms of one cause are one defect; one fix that ends two
causes ends two defects. A record found to be a duplicate or not a defect keeps its number and says so in `disposition`; only
`defect` is counted.

How to add one: `node tools/records.mjs new bug "What goes wrong"`, which copies [`template.md`](template.md) to `BUG-NNNN.md` with
the next free number. Fill its front matter, then run `node tools/records.mjs index --write`, which adds its row below.
`node tools/check.mjs` fails on a feature it names that has no record. A defect is a record **by its fix's commit at the latest**, and
that commit names it: `fix(scope): ... (BUG-NNNN)`. A security fix says so too (`(security, BUG-NNNN)`, [git.md](../guide/git.md)).

The steps of a security defect wait until its fix is released, in a repository written to be published.

<!-- records:bug:start -->
<!-- Made by `node tools/records.mjs index --write` from each defect's front matter: change those, not this table. -->

| Defect | Feature | Type | Severity | Status | Fixed by |
|---|---|---|---|---|---|
| [BUG-0001](BUG-0001.md) A silent parent in the distributed network was kept for two minutes | [FEAT-0001](../features/FEAT-0001.md) R14 | function | minor | Fixed | 914ac22 |
| [BUG-0002](BUG-0002.md) A request for the privileged users got no answer | [FEAT-0001](../features/FEAT-0001.md) R27 | function | minor | Fixed | 914ac22 |
| [BUG-0003](BUG-0003.md) UPnP search leaves from one adapter | [FEAT-0001](../features/FEAT-0001.md) R36 | function | major | Fixed | 77b989b |
| [BUG-0004](BUG-0004.md) A candidate parent that cannot be dialled is never asked to connect | [FEAT-0001](../features/FEAT-0001.md) R14 | function | minor | Open | \<the commit> |
| [BUG-0005](BUG-0005.md) The login never told the server the branch, so no parent was proposed | [FEAT-0001](../features/FEAT-0001.md) R14 | function | major | Open | \<the commit> |
| [BUG-0006](BUG-0006.md) A parent that goes costs the rest of the list | [FEAT-0001](../features/FEAT-0001.md) R14 | function | minor | Open | \<the commit> |
| [BUG-0007](BUG-0007.md) Stats says there is a parent while one is only being looked for | [FEAT-0001](../features/FEAT-0001.md) R14 | function | minor | Open | \<the commit> |

<!-- records:bug:end -->
