# Priorities

The one plan: what is open, in order. It orders; it does not describe. What is built is in the
[feature records](../features/README.md), and why in the [ADRs](README.md).

Each item names the planned requirement (`FEAT-NNNN R3`) or the ADR part (`ADR-NNNN part B`) it advances, its effort (a planning
estimate, not a measurement) and what it waits on. A finished item leaves this list: its record says it is built.

| # | Item | Advances | Effort | Waits on |
|---|---|---|---|---|
| 1 | Make the repository public, then read the first run of `ci.yml` and `assurance.yml` on GitHub, and fix what it shows | ADR-0004 | 1 hour | the owner |
| 2 | Have a real client connect to this client's obfuscated port, with that port forwarded by hand | FEAT-0001 R35 | hours | a forwarded port, and a second account or a client that obfuscates |
| 3 | Tag a first version: follow Releases in `docs/guide/development.md`, and read the first run of `release.yml` | ADR-0001, ADR-0007 | 1 hour | the owner's approval, after item 1 |
