# zito

[![license](https://img.shields.io/badge/license-MIT-blue)](LICENSE)
[![reference](https://pkg.go.dev/badge/github.com/pomentum/zito.svg)](https://pkg.go.dev/github.com/pomentum/zito)
[![website](https://img.shields.io/badge/website-www.pomentum.dev-blue)](https://pomentum.dev)

> **zito** */ziˈto/* — from Greek **ζητώ** (*zitó*): *to seek, search for, request.*

**zito is a Go library for the Soulseek network.** Your program imports it to log in, search, share files, browse other users and
download from them. It has no window, no database and no dependency beyond the Go standard library.

Soulseek is a peer-to-peer network where people share files, mostly music, directly with each other. A program needs a client to join
it, and zito is that client as a library. Your program keeps what is its own: the files it downloads, the folders it shares, its settings
and what a person sees.

- **Small to use.** One call logs in, and one call searches. Sharing, browsing and downloading are a call each.
- **Standard library only.** No other module and no cgo. It builds for Linux, macOS, Windows and FreeBSD.
- **Nothing is done unasked.** A client that only searches opens no port. Sharing, port mapping, children and obfuscation each need a setting.
- **Kind to the network.** Searches are spaced and kept, and a client that floods is the one the network bans, so zito limits its own answers.
- **Careful with strangers.** A message from the network is checked before it is used, and a peer never sees a path of your machine.

```bash
go get github.com/pomentum/zito@latest
```

It needs Go 1.23. While the version is below 1.0, a release may change the names of the public packages, so pin the version you use. [Use](#use) shows the first calls.

## What it covers

| Area | What the library does |
|---|---|
| Session | Logs in, pings the server, and `Keep` opens a session again after one ends |
| Searching | Searches the network, one user, a room or a wishlist, and spaces the searches so the network is spared (`Pacer`, `Searches`, `Query`) |
| Sharing | Answers the searches of others from an index of the files you choose, with no path of your machine in the answer |
| People | Watches users, reads their status and statistics, interests, recommendations and privileges |
| Rooms and messages | Lists, joins and leaves rooms, says things in them, manages private rooms, and sends and receives private messages as events |
| Browsing | Asks a user for their list of files, for one folder, and for their info, and answers the same from the index |
| Transfers | Downloads a file into a writer you give it, with a resume offset, and uploads the files of the index with a queue, slots and an optional rate cap |
| Distributed network | Takes a parent, answers what comes down, and takes children of its own under the server's speed rule |
| Obfuscation | Where asked for, listens on a second port for obfuscated peer connections, tells the server, and dials the obfuscated port of a peer that has one |
| Reaching you | Asks the router to forward the listen port by NAT-PMP or UPnP, and removes the mapping when the session closes |

[FEAT-0001](docs/features/FEAT-0001.md) lists, requirement by requirement, what is built and how it was shown, and
[the architecture](docs/architecture.md) says how the library is put together. No other Go library for Soulseek was compared feature by
feature, so this page makes no comparison with one.

## Status

zito is early: its version is below 1.0, and some parts are not proven on the real network.
[FEAT-0001](docs/features/FEAT-0001.md) says, requirement by requirement, what is built and how it was shown, and the
[priorities](docs/adrs/priorities.md) say what is next.

| Where it was shown | What |
|---|---|
| On the real network | Login, the room list, user status and statistics, interests and recommendations, rooms, private messages and status changes. Searches of the network, of a user and of a room. Finding, browsing and downloading a file between two accounts. Keeping a session open and logging in again after a cut or after the account logged in elsewhere. Port mapping by UPnP on a real router. Dialling the obfuscated port of peers (14 of 15 answered). |
| On the real network, but not every time | Joining the distributed network under a parent. In one run 3096 searches reached a client in 90 seconds. In other runs the server named no parent or none joined: see [BUG-0005](docs/bugs/BUG-0005.md). |
| Against stand-ins on one machine only | Giving days of privileges, a wishlist search, taking children, port mapping by NAT-PMP, and obfuscated connections that peers open to this client (off unless asked for). |

A client that shares gives the files of its index to any peer that asks, so share only files you are content to give away.

## Use

zito has three packages:

| Package | What it is |
|---|---|
| `github.com/pomentum/zito` | The client: login, search, the listener for peers, answers to the searches of others, and the means to spare the network |
| `github.com/pomentum/zito/proto` | The protocol: the framing and the messages. It opens no connection and no file |
| `github.com/pomentum/zito/share` | The index of the files a client shares, and the one lookup from a name a peer sends to a file |

```go
func find(ctx context.Context) error {
	s, err := zito.Open(ctx, zito.Config{Username: "demo", Password: "..."})
	if err != nil {
		return err // a zito.ErrLogin says why the server refused
	}
	defer s.Close()

	const token = 1 // each search under way has a token of its own
	answers, err := s.Search(ctx, "some words", token)
	if err != nil {
		return err
	}
	for r := range answers {
		fmt.Println(r.Username, len(r.Files))
	}
	return nil
}
```

To share, give the client an index of the files and a port to listen on. It names each file by its folder and its place under it, and never
by a path of the machine:

```go
ix := share.NewIndex()
ix.Set([]share.Entry{{Folder: "Crates", Rel: "House/Acme - Demo One.flac", Path: "/home/demo/music/House/Acme - Demo One.flac", Size: 1000}})
s, err := zito.Open(ctx, zito.Config{
	Username: "demo", Password: "...",
	Listen:  ":2234", // opens a port; leave it empty to only search
	Sharing: &zito.Sharing{Index: ix},
})
```

A search costs the network something, and Soulseek publishes no limit. `zito.Pacer` spaces searches, `zito.Searches` keeps what a
search found, and `zito.Query` writes words as the network reads them. A client that only searches opens no port. Set
`Config.Listen` and `Config.Sharing` only to share files.

What the server tells the client without being asked (private messages, who joined a room, a change of status, an upload that ended) comes on
`Session.Events()`. A program that reads too slowly loses the oldest events, and `Stats().EventsDropped` counts them.

```go
s.Message("someone", "hello")
state, err := s.Join(ctx, "Some Room", false)
list, err := s.Browse(ctx, "someone")                                  // what they share
n, err := s.Download(ctx, "someone", `Crates\House\Acme - Demo One.flac`, w, 0)     // w is any io.Writer, 0 is where to start
```

Runnable forms of these, and of `Keep` and of the options for children and port mapping, are in `example_test.go` and on pkg.go.dev.

## Develop

```bash
node tools/install-hooks.mjs   # once per clone
node tools/check.mjs           # every check: the format, the records, vet, the tests and a type check for three systems
CGO_ENABLED=0 go test ./...
```

The tests run against stand-ins on this machine and never reach the Soulseek network. Tests of the real network are in `tests/realnetwork*_test.go`.
They run only when they are given accounts, which they never make. `node tools/real-network.mjs` runs them: it asks for the accounts, does not
echo a password, and keeps a password out of every file and out of the output.

## Documentation

| For | Read |
|---|---|
| All of it, by what you want to do | [`docs/README.md`](docs/README.md) |
| Working on the repository, people and agents alike | [`docs/guide/development.md`](docs/guide/development.md), [`docs/guide/git.md`](docs/guide/git.md) |
| How the library is put together, and what its API offers | [`docs/architecture.md`](docs/architecture.md) |
| Why it is built as it is | [Architecture decisions](docs/adrs/README.md) |
| What it does | [Feature records](docs/features/README.md) |
| Known defects | [Defect records](docs/bugs/README.md) |
| The evidence behind a decision | [Research](docs/research/README.md) |
| Reporting a security problem | [`SECURITY.md`](SECURITY.md) |
| Contributing | [`CONTRIBUTING.md`](CONTRIBUTING.md) |

## Licence

MIT, Copyright 2026 Pomentum (<https://pomentum.dev>): see [`LICENSE`](LICENSE) and [`NOTICE`](NOTICE); [`REUSE.toml`](REUSE.toml) says
which licence covers which path. zito uses no third-party code, and says what else it holds in
[`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md).
