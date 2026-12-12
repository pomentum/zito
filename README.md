# zito

> **zito** */ziˈto/* — from Greek **ζητώ** (*zitó*): *to seek, search for, request.*

A lightweight Go client library for the Soulseek peer-to-peer protocol.

By [Pomentum](https://pomentum.dev).

## Status

Early. The library logs in, searches, joins rooms, sends messages, browses users, shares an index of files, answers the searches of others and transfers files. Rooms, messages and transfers are shown against stand-ins on one machine, and not yet on the real network (the records say which). A client that shares gives the files of its index to any peer that asks, so share only files you are content to give away.
What is built is in the [feature records](docs/features/README.md), what is next in the [priorities](docs/adrs/priorities.md).

## What it covers

The search side of Soulseek: logging in, searching, answering the searches of others and sparing the network. It is not a full client yet.
[FEAT-0001](docs/features/FEAT-0001.md) lists, area by area, what is built and what is not, and [the priorities](docs/adrs/priorities.md)
say what comes next. No other Go library for Soulseek was compared feature by feature, so this page makes no comparison with one.

## Use

zito needs Go 1.27.1 and no other module. No version is tagged yet, so `go get github.com/pomentum/zito@main` gives a pseudo-version of a commit. It has three packages:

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

## Develop

```bash
node tools/install-hooks.mjs   # once per clone
node tools/check.mjs           # every check: the format, the records, vet, the tests and a type check for three systems
CGO_ENABLED=0 go test ./...
```

The tests run against stand-ins on this machine and never reach the Soulseek network. One test, in `tests/realnetwork_test.go`, shares three
tiny files on the real network, and it runs only when it is given an account (`ZITO_TEST_SOULSEEK_USER`,
`ZITO_TEST_SOULSEEK_PASSWORD` and `ZITO_TEST_SOULSEEK_SHARE=1`).

## Documentation

| For | Read |
|---|---|
| Working on the repository, people and agents alike | [`docs/guide/development.md`](docs/guide/development.md), [`docs/guide/git.md`](docs/guide/git.md) |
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
