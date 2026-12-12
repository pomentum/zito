package zito_test

import (
	"fmt"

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
