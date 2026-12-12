# Architecture

How zito is built, and what a program can ask of it. This page says how the library is put together and what its API offers. What is built
and what is not, requirement by requirement, is in [FEAT-0001](features/FEAT-0001.md), and why it is built this way is in the
[architecture decisions](adrs/README.md): this page does not repeat either.

## What zito is, and is not

zito is a library for a program that talks to the Soulseek network. It is not a program: it has no window, no settings file and no
database, and it opens no file of its own except to read a file that a program put in its index of shared files. The program owns the
files it downloads (it gives zito a writer), the folders it shares (it gives zito an index), and everything it shows a person.

## Design rules

| Rule | What it means in the code |
|---|---|
| Standard library only | `go.mod` has no dependency. Even the plain HTTP that port mapping needs is a small client of its own (`src/lanhttp.go`) |
| The network is spared | Searches are spaced and kept (`Pacer`, `Searches`), the same question to the same user is answered once a minute, and a client that floods is the one that gets banned |
| Input from the network is hostile | Every length is checked before anything is allocated, every list has a limit, and a message cut short is an error, never a panic |
| A peer never sees a path of this machine | A file has a virtual name (`Folder\Rel\Path`), and the one lookup from that name to a path is `share.Index.Resolve` |
| Nothing is done unasked | The listener, port mapping, children, sharing and obfuscation each need a setting. A client that only searches opens no port |
| A session ends cleanly | `Close` ends every connection, closes the event channel, and removes a port mapping before it returns |

## The packages

```mermaid
flowchart TD
    P[Your program]
    Z["zito: the public client"]
    PR["zito/proto: the messages"]
    SH["zito/share: the index of shared files"]
    S["src: the code of the client"]
    P --> Z
    P --> PR
    P --> SH
    Z -.->|made by go generate| S
    PR -.->|made by go generate| S
    SH -.->|made by go generate| S
    S --> PR
    S --> SH
```

| Package | What it holds |
|---|---|
| `zito` | The client: `Open`, `Session`, `Keep`, `Config`, `Sharing`, `PortMap`, the events, `Pacer`, `Searches` and `Query` |
| `zito/proto` | The framing and every message of the protocol, as functions that build a message and functions that read one. It opens no connection and no file |
| `zito/share` | The index of the files a client shares, and the lookup from a name a peer sends to a file |

The three public packages are generated from `src/`, `src/proto` and `src/share` by `go generate ./...` (the generator is in
`src/internal/forwards`). Each name is forwarded with its documentation, so the code is written once and the public API cannot drift
from it. A test compares the generated files with what the generator makes.

## One session, many connections

A `Session` is one login. It holds the connection to the server and the connections to peers, and it is safe for use by several goroutines.

```mermaid
flowchart LR
    subgraph Session
        RS[read the server]
        AC[accept peers]
        PG[ping the server]
        MP[map the port]
        PA[hold a parent]
    end
    SRV[(Soulseek server)]
    PEER[(Peers)]
    PAR[(A parent)]
    KIDS[(Children)]
    RS <--> SRV
    PG --> SRV
    AC <--> PEER
    PA <--> PAR
    AC --> KIDS
    MP -.-> ROUTER[(Your router)]
    RS --> EV[Events channel]
```

| Goroutine | What it does |
|---|---|
| Read the server | Reads every message of the server and hands it to what waits for it: a request, a search, a connection to open, or the events |
| Accept peers | Takes a connection a peer opened, reads what it is for (messages, a file, or a child) and hands it on |
| Ping the server | Sends a ping each minute, and ends the session if the server cannot be written to |
| Hold a parent | Joins the distributed network under a client the server proposed, asks the server to have a candidate connect when it cannot be dialled, answers what comes down, drops a parent that is silent, and goes on with the rest of the list when a parent goes |
| Map the port | Asks the router to forward the listen port, renews the lease at half of it, and removes the map at the end |

The connections to peers are counted: a session holds at most 64 at once, and an answer to a search, a scan of the index for one, and a
request to a peer each have a limit of their own. Past a limit, work is dropped, never queued without end.

### Asking, and being told

There are two ways a message reaches a program.

- **A request has an answer.** A method such as `Session.Interests` sends the request and waits for the one message that answers it. The wait
  is keyed by the message's code and, where it has one, a name or a token, so two requests at once do not take each other's answers. A
  wait ends with the answer, `ErrNoReply` after 20 seconds, or the end of the session.
- **The rest are events.** What the server tells the client unasked (a private message, who joined a room, a change of status) and what
  happens on its own (an upload ended, a port was mapped) comes on `Session.Events()`, a channel of 256. A program that reads too slowly
  loses the oldest events and `Stats().EventsDropped` counts them. The channel is closed when the session ends.

### Searching and answering

```mermaid
sequenceDiagram
    participant Program
    participant Session
    participant Server
    participant Peer
    Program->>Session: Search words and token
    Session->>Server: the search
    Server-->>Peer: passes it on
    Peer->>Session: a connection with its answer
    Session-->>Program: each answer on a channel
```

The other way, a search of another user reaches the session from the server or from its parent in the distributed network. The session
matches it against the index (at most eight at a time), builds an answer of at most `Limit` files with virtual names, and delivers it by
connecting to the asker, or by asking the server to have the asker connect when it cannot be reached.

### Browsing and transfers

```mermaid
sequenceDiagram
    participant D as Downloader
    participant U as Uploader
    D->>U: queue this file
    Note over U: waits for a free slot
    U->>D: transfer request with the size
    D->>U: allowed
    U->>D: opens a file connection and sends the token
    D->>U: the offset to start from
    U->>D: the bytes
```

- **Downloading** is one call, `Session.Download`. It queues the file, waits as long as the context allows, accepts the file connection
  (directly or after the server asked this client to connect), sends the offset the program gave, and copies the bytes to the program's
  writer. It never opens a file.
- **Uploading** is the other half, run by the session when a peer queues a file of the index. Each user has a queue (50 files, 1000 in
  all), `Sharing.UploadSlots` uploads run at once, and a file is opened read-only after `Resolve` found it in the index. A path the index
  does not hold is refused with the protocol's reason, whatever the peer wrote.
- **Browsing** answers a peer's request for the list of shared files, a folder or this user's info from the index, with virtual paths only.

### Obfuscated connections

Where a program sets `Config.Obfuscated`, the session opens a second listener (the listen port plus one, or `ObfuscatedListen`) and tells the
server its port. A connection to that port is wrapped in a layer that gives back plain bytes and obfuscates what is written: each message has a key of its own,
and the layer never reads past the end of a message. A connection of type P stays obfuscated, and one of type F or D is obfuscated in its first message only,
after which the layer is switched off. When a peer announces an obfuscated port, the client dials it first and falls back to the plain port. Only the plain port
is forwarded by `MapPort`. [ADR-0006](adrs/ADR-0006.md) says why, and what is not yet shown against a real client.

### The distributed network

A client that shares joins the network of searches as a leaf under a parent the server proposes. At login it tells the server that it has no
parent, that it is the root of its own branch, and at level 0. The session tells the server whether it
has a parent, answers the searches that come down, and, when `Sharing.Children` is set, takes children of its own: it tells each its
branch level and root, and passes every search on to them unchanged. The number of children is held by the server's speed rule when the
program says how fast it uploads. When the parent is lost the children are told this client is a root, and when the server orders a
reset, every connection of the network is dropped.

## What a program can ask of it

| Area | Calls and events |
|---|---|
| Session | `Open`, `Close`, `Done`, `Err`, `Stats`, `Addr`, `Events`, `Keep` |
| Searching | `Search`, `SearchUser`, `SearchRoom`, `Wishlist`, `WishlistInterval`, `Excluded`, `Query`, `Pacer`, `Searches` |
| Sharing | `Sharing` and `share.Index`, `UpdateShared`, the answers to the searches of others |
| Users | `Watch`, `Unwatch`, `UserStatus`, `UserStats`, `UserInfo`, `Interests`, `Like`, `Unlike`, `Hate`, `Unhate`, `Recommendations`, `GlobalRecommendations`, `SimilarUsers`, `ItemRecommendations`, `ItemSimilarUsers` |
| Rooms | `Rooms`, `Join`, `Leave`, `Say`, `SetTicker`, `JoinGlobal`, `LeaveGlobal`, and the private room calls `AddMember`, `RemoveMember`, `AddOperator`, `RemoveOperator`, `CancelMembership`, `CancelOwnership`, `AllowInvitations` |
| Messages | `Message`, `MessageMany`, and the private messages that arrive as events |
| Privileges | `Privileges`, `PrivilegedUsers`, `GivePrivileges` |
| Files | `Browse`, `Folder`, `Download`, `PlaceInQueue`, and the `Uploaded` event |
| Network | `Sharing.Children`, `Sharing.UploadSpeed`, `Config.ParentIdle`, `Config.MapPort` with the `PortMapped` and `PortMapFailed` events, `Config.Obfuscated` and `ObfuscatedListen` |
| Reconnecting | `Keep`, `Config.RetryMin`, `Config.RetryMax`, `Config.PingEvery` |
| The wire | Everything in `proto`, for a program that wants a message of its own |

Each call has a comment on pkg.go.dev, and `example_test.go` has runnable forms of the larger ones.

## How it is tested

The tests are black-box: they are in `tests/`, in a package of their own, and reach the code only through the public packages. A fake
server, a fake peer and a fake router stand in for the network on this machine, and no test reaches a network outside it. A test of a
requirement names it (`FEAT-0001 R14`), and a test of a defect fails without its fix. The tests of the real network are separate, run
only when they are given accounts, and are run by `node tools/real-network.mjs`.

## Adding to it

1. Write the message in `src/proto`: a function that builds it and a function that reads it, with a limit on every length, and a test of
   its bytes.
2. Write the call in `src` (a method of `Session`) and, for what the server sends unasked, its event in `src/events.go`.
3. Write the test against the fake server, and name the requirement.
4. Run `go generate ./...` to forward the new names, then `node tools/check.mjs`.
5. Change the feature record in the same commit, and write an ADR first when the change alters an invariant or a public surface.
