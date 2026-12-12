# Priorities

The one plan: what is open, in order. It orders; it does not describe. What is built is in the
[feature records](../features/README.md), and why in the [ADRs](README.md).

Each item names the planned requirement (`FEAT-NNNN R3`) or the ADR part (`ADR-NNNN part B`) it advances, its effort (a planning
estimate, not a measurement) and what it waits on. A finished item leaves this list: its record says it is built.

| # | Item | Advances | Effort | Waits on |
|---|---|---|---|---|
| 1 | Fix the billing of the `pomentum` account so that CI runs, and get one green run | ADR-0004 | 1 hour | the owner |
| 2 | Accept ADR-0005 once its built parts (A, B, C) are read | ADR-0005 | 1 hour | the owner |
| 3 | Obfuscation, once a test vector or a peer that obfuscates is found | FEAT-0001 R35 | days | item 2 |
| 4 | Prove an answer and a transfer end to end on the real network with a second account | ADR-0002, ADR-0005 | 1 hour | a second Soulseek account |
| 5 | Tag a first version | ADR-0001 | 1 hour | the owner's approval, after items 1 and 4 |
