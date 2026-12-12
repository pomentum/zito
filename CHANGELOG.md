# Changelog

All notable changes, newest first. Add each change under `## Unreleased` in the commit that makes it; a release moves the entries
under its own heading (`chore: release X.Y.Z`). A security fix says so.

## Unreleased

## 0.2.0 - 2026-12-12

A version below 1.0 may change the names of its public packages. The library's calls are the same as in 0.1.0.

### Fixed

- `Stats().HasParent` was true while a search for a parent was under way, and after a parent went, until the list was tried: it is now true only while a parent is joined (BUG-0007, FEAT-0001 R14).

### Changed

- The README starts with an introduction and the badges, shows where each part was shown as a table, and names no version, so that it does not go stale. `docs/README.md` is a new index of the documentation.
- CI: `actions/setup-go` is v7.1.0, which runs on Node 24, and the Go cache is off, since the module has no dependency.

## 0.1.0 - 2026-12-12

The first release. A version below 1.0 may change the names of its public packages.

### Changed

- `go.mod` names Go 1.23.0, the least that builds the library and its tests, where it named 1.27.1 (ADR-0001). CI still runs 1.27.1.

### Added

- `.github/workflows/release.yml` makes the GitHub release when a tag `vX.Y.Z` is pushed, with the notes of the changelog, the SBOM, the CBOM and the coverage report, once the checks of the commit have passed (ADR-0007). `tools/release-notes.mjs` takes the notes out of the changelog.
- Obfuscated peer connections, off unless `Config.Obfuscated` is set: a second listener (`ObfuscatedListen`), its port told to the server, and the obfuscated port of a peer dialled first (FEAT-0001 R35 and R38, ADR-0006). The cipher is built from the steps and the worked example of one open-source client's documentation. Dialling the obfuscated port of real peers worked on the real network (14 of 15 answered), and the listener is shown against stand-ins only.
- `proto.Keystream`, `Obfuscate` and `Deobfuscate`, `SetListenPortObfuscated`, and the obfuscation fields of `PeerAddress` and `ConnectToPeer`. `ParsePeerAddress` reads the obfuscated port at 16 or 32 bits.

- Rooms, private messages, users, interests, privileges and the searches of one user, a room and a wishlist, with `Session.Events` for what the server pushes (FEAT-0001 R23 to R28 and R37, ADR-0005 part A). Rooms, private messages, status changes and the searches of a user and a room were shown between two accounts on the real network.
- Browsing a user, asking for a folder and for user info, and downloading and uploading files with a queue, slots and resume (FEAT-0001 R29 to R31, ADR-0005 parts B and C), shown between two accounts on the real network. A client that shares now gives the files of its index to the peers that ask.
- Children in the distributed network: `Sharing.Children` and `Sharing.UploadSpeed` let a client take children under the server's speed rule, tell each its branch level and root, and pass on the searches it gets (FEAT-0001 R32, ADR-0005 part D).
- `Keep` opens a session again after one ends, with a growing wait (`Config.RetryMin`, `RetryMax`), and not after a refused login or a login from elsewhere. The session pings the server every `Config.PingEvery` and turns on TCP keep-alive (FEAT-0001 R33 and R34, ADR-0005 part D).
- `Config.MapPort` asks the router to forward the listen port by NAT-PMP (the program gives the gateway) and UPnP, renews it, tells the server the port the router gave and removes it on `Close`; the events `PortMapped` and `PortMapFailed` say what happened (FEAT-0001 R36, ADR-0005 part D). UPnP uses a small HTTP client of its own and not `net/http`, which govulncheck found flaws in.
- `node tools/real-network.mjs` runs the tests of the real network with the owner's accounts, without keeping a password.
- A parent in the distributed network that sends nothing for `Config.ParentIdle` (1 minute) is dropped and the server is asked for another. Before, a silent parent was kept for two minutes (FEAT-0001 R14).
- `PrivilegedUsers` gives the list the server sends at login, since the real server does not answer a request for it (FEAT-0001 R27).
- Opt-in tests of two accounts against each other on the real network (`tests/realnetwork_peer_test.go`).
- Coverage, a CycloneDX SBOM and CBOM, a vulnerability scan and a secrets scan in CI (`assurance.yml`, `tools/sbom.mjs`, `tools/cbom.mjs`; both files are made, not kept in git; FEAT-0001 R21, ADR-0004).
- The repository, from the template.
- The library, taken from the program it was written in: the protocol (`proto`), the client (`zito`) with the pacer and the search keeper, and the index of shared files (`share`), with their tests (FEAT-0001, ADR-0001, ADR-0002, ADR-0003).

### Fixed

- The login never told the server the branch root and level, and the server proposed no parent: it does now (BUG-0005, FEAT-0001 R14).
- When a parent went, the other candidates of its list were never tried: they are now (BUG-0006, FEAT-0001 R14).
- A candidate parent that could not be dialled was never asked, through the server, to connect: the library now does, for up to 3 candidates of a list, when it listens (BUG-0004, FEAT-0001 R14).
- UPnP port mapping found no router on a machine with several adapters: the search for it now leaves from every adapter (BUG-0003, FEAT-0001 R36).

- Limits on hostile input found in review (FEAT-0001 R22): a frame is read as it arrives and not allocated from its announced length; a user name is at most 64 bytes with no control character; searches are matched off the read loop, at most 8 at once, after the minute's budget is looked at; a connection slot is taken before a dial; a second search with a token in use is refused; a search that panics no longer leaves later callers waiting; a caller that joined a search whose first caller gave up searches again; an index nobody made with `NewIndex` is empty and does not panic; the listener goes on after a temporary error.
