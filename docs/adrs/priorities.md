# Priorities

The one plan: what is open, in order. It orders; it does not describe. What is built is in the
[feature records](../features/README.md), and why in the [ADRs](README.md).

Each item names the planned requirement (`FEAT-NNNN R3`) or the ADR part (`ADR-NNNN part B`) it advances, its effort (a planning
estimate, not a measurement) and what it waits on. A finished item leaves this list: its record says it is built.

| # | Item | Advances | Effort | Waits on |
|---|---|---|---|---|
| 1 | Make the repository public, then read the first run of `ci.yml` and `assurance.yml` on GitHub, and fix what it shows | ADR-0004 | 1 hour | the owner |
| 2 | Have a real client connect to this client's obfuscated port, with that port forwarded by hand | FEAT-0001 R35 | hours | a forwarded port, and a second account or a client that obfuscates |
| 3 | Prove an answer and a transfer end to end on the real network with a second account | ADR-0002, ADR-0005 | 1 hour | a second Soulseek account |
| 4 | Tag a first version | ADR-0001 | 1 hour | the owner's approval, after items 1 and 3 |
