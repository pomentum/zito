# Changelog

All notable changes, newest first. Add each change under `## Unreleased` in the commit that makes it; a release moves the entries
under its own heading (`chore: release X.Y.Z`). A security fix says so.

## Unreleased

### Added

- Coverage, a CycloneDX SBOM and CBOM, a vulnerability scan and a secrets scan in CI (`assurance.yml`, `tools/sbom.mjs`, `tools/cbom.mjs`; both files are made, not kept in git; FEAT-0001 R21, ADR-0004).
- The repository, from the template.
- The library, taken from the program it was written in: the protocol (`proto`), the client (`zito`) with the pacer and the search keeper, and the index of shared files (`share`), with their tests (FEAT-0001, ADR-0001, ADR-0002, ADR-0003).

### Fixed

- Limits on hostile input found in review (FEAT-0001 R22): a frame is read as it arrives and not allocated from its announced length; a user name is at most 64 bytes with no control character; searches are matched off the read loop, at most 8 at once, after the minute's budget is looked at; a connection slot is taken before a dial; a second search with a token in use is refused; a search that panics no longer leaves later callers waiting; a caller that joined a search whose first caller gave up searches again; an index nobody made with `NewIndex` is empty and does not panic; the listener goes on after a temporary error.
