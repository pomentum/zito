package share_test

import (
	"fmt"

	"github.com/pomentum/zito/share"
)

// An index names a file by its folder and its place under it, and never by a path of the machine.
func Example() {
	ix := share.NewIndex()
	ix.Set([]share.Entry{{Folder: "Crates", Rel: "House/Acme - Demo One.flac", Path: "/home/demo/music/House/Acme - Demo One.flac", Size: 1000}})
	found, total := ix.Search("demo", 10)
	fmt.Println(total, found[0].Name)
	// Output: 1 Crates\House\Acme - Demo One.flac
}
