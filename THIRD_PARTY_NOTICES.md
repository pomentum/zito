# Third-party notices

zito is licensed under MIT (see `LICENSE`, `NOTICE` and `REUSE.toml`). The software listed below is not part of that grant: it comes
from other projects and remains under its own licence.

**Every dependency added to the tree adds a row here in the same commit**, with its pinned version, its licence and where it is
used. A dependency removed removes its row. Licences are those read from the package registry, the installed package or the
project page on the date the row was written.

## Rules

- zito's own work is under the licence `REUSE.toml` gives each path, MIT by default.
- Permissive licences (MIT, BSD, ISC, Apache-2.0) are added freely. A copyleft licence (GPL, AGPL, MPL, and the like) needs an ADR
  first, saying how it is kept apart from the code (a service run unmodified, not linked or bundled).
- A licence that forbids use, sale or a field of work is not added.
- Software run as a separate service or image is listed too, with how it is used.
- Fonts, icons, images and data count as software here.

## Software in the tree

| Software | Licence | Status | Notes |
|---|---|---|---|
| (no third-party code) | | | zito imports only the Go standard library |
| Bytes of messages written by soul v1.1.0 (github.com/bh90210/soul) | Unlicense | Data in `tests/proto_test.go` | The test compares what zito writes with bytes a library for the protocol wrote on 2026-12-11. No code of soul is in the tree |
