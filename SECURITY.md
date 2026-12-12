# Security policy

## Reporting a vulnerability

Please do not open a public issue, discussion or pull request for a security problem.

Write to **[community@pomentum.dev](mailto:community@pomentum.dev)**, or use GitHub's private reporting
(<https://github.com/pomentum/zito/security/advisories/new>). Leave secrets and customer data out of the first message; we answer and
agree how to send anything sensitive. The maintainers alone read it, and the fix is prepared privately.

A useful report says:

- what is affected, and in which version or commit;
- the steps that show the problem, and what an attacker gains;
- whether you want to be credited in the advisory, and under which name.

We aim to acknowledge a report within a week and to agree a disclosure date with you. A fix is released with a
`fix(scope): ... (security)` entry in the [changelog](CHANGELOG.md).

## What counts

zito reads what strangers send: a server, and any user who connects to the port it listens on when it shares. A problem counts when:

- a message from the network makes the program panic, hang, or use memory or time past the limits in
  [FEAT-0001](docs/features/FEAT-0001.md) (R9, R22);
- a peer learns a path of the machine that shares, or gets a file that is not in the shared index;
- the program opens a port when it was not asked to share;
- the program sends more than the limits on answers say (R12), which can get an account banned.

A flaw of the Soulseek protocol itself, or of the network's server, is not zito's: report it to its owners.

## Supported versions

Version 0.1.0 is the first release. The latest release and the latest commit of `main` get fixes. Once there are several minor versions, the latest one gets them.
