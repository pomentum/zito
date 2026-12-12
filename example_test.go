package zito_test

import (
	"context"
	"fmt"
	"os"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/proto"
	"github.com/pomentum/zito/share"
)

// A client that shares answers a search of another user from its index, and the answer holds no path of the machine.
func ExampleSharing() {
	ix := share.NewIndex()
	ix.Set([]share.Entry{{Folder: "Crates", Rel: "House/Acme - Demo One.flac", Path: "/home/demo/music/House/Acme - Demo One.flac", Size: 1000}})
	sh := &zito.Sharing{Index: ix}
	resp, ok := sh.Answer("demo", proto.IncomingSearch{Username: "someone", Token: 7, Query: "demo one"})
	fmt.Println(ok, len(resp.Files), resp.Files[0].Name)
	// Output: true 1 Crates\House\Acme - Demo One.flac
}

// A program says what it does with a session in the function Keep calls, and Keep opens another session when one ends. It stops when the
// context ends, when the server refuses the login, and when the account logged in somewhere else.
func ExampleKeep() {
	cfg := zito.Config{Username: "demo", Password: "..."}
	err := zito.Keep(context.Background(), cfg, func(s *zito.Session) {
		go func() {
			for e := range s.Events() { // the channel is closed when the session ends
				if m, ok := e.(proto.PrivateMessage); ok {
					fmt.Println(m.Username, "wrote:", m.Text)
				}
			}
		}()
	})
	fmt.Println(err) // why Keep stopped
}

// Download asks a user for a file, waits in their queue as long as the context allows, and writes the bytes to a writer the program owns.
// A program that already has the first bytes of the file passes how many, and gets the rest. zito opens no file itself.
func ExampleSession_Download() {
	ctx := context.Background()
	s, err := zito.Open(ctx, zito.Config{Username: "demo", Password: "...", Listen: ":2234"})
	if err != nil {
		return
	}
	defer s.Close()
	list, err := s.Browse(ctx, "someone") // what they share, folder by folder
	if err != nil || len(list.Public) == 0 || len(list.Public[0].Files) == 0 {
		return
	}
	dir := list.Public[0]
	f, err := os.Create("download.part")
	if err != nil {
		return
	}
	defer f.Close()
	n, err := s.Download(ctx, "someone", dir.Path+"\\"+dir.Files[0].Name, f, 0)
	fmt.Println(n, err)
}

// A client that shares can take children in the distributed network and ask the router to forward its port. Both are off unless asked for.
func ExampleConfig() {
	ix := share.NewIndex()
	cfg := zito.Config{
		Username: "demo", Password: "...",
		Listen: ":2234",
		Sharing: &zito.Sharing{
			Index:       ix,
			UploadSlots: 2,       // files sent at once
			UploadRate:  0,       // bytes a second for one upload, 0 for no cap
			Children:    10,      // clients that may take this one as their parent
			UploadSpeed: 1 << 20, // bytes a second this client uploads, which the server's rule weighs
		},
		MapPort:    &zito.PortMap{UPnP: true, Gateway: "192.168.1.1"}, // UPnP, and NAT-PMP at that router
		Obfuscated: true,                                              // a second port, the listen port plus one, for obfuscated peers
	}
	_ = cfg
}
