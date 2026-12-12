package zito_test

import (
	"strings"
	"testing"

	"github.com/pomentum/zito/share"
)

func entries() []share.Entry {
	return []share.Entry{
		{Folder: "Crates", Rel: "House/Acme - Demo One (Original Mix).mp3", Path: `D:\music\house\a1.mp3`, Size: 7000000, BitRate: 320, Length: 400},
		{Folder: "Crates", Rel: "House/Acme - Demo Two (Dub).flac", Path: `D:\music\house\a2.flac`, Size: 30000000, SampleRate: 44100, BitDepth: 16, Length: 380},
		{Folder: "Crates", Rel: "Techno/Demo Artist - Loop.wav", Path: `D:\music\techno\b1.wav`, Size: 50000000},
		{Folder: "Archive", Rel: "Acme - Old Demo.mp3", Path: `E:\old\c1.mp3`, Size: 5000000},
	}
}

// ADR-0002: a peer names a virtual path, made from the folder's name and the place under it, and never a path of this machine.
// FEAT-0001 R16.
func TestAFileIsSeenByAVirtualPathAndNeverByItsPlaceOnThisMachine(t *testing.T) {
	ix := share.NewIndex()
	if n := ix.Set(entries()); n != 4 {
		t.Fatalf("took %d", n)
	}
	got, total := ix.Search("demo one", 10)
	if total != 1 || got[0].Name != `Crates\House\Acme - Demo One (Original Mix).mp3` || got[0].Extension != "mp3" || got[0].BitRate != 320 {
		t.Fatalf("%+v", got)
	}
	for _, f := range ix.Folder("Crates") {
		for _, banned := range []string{`D:\`, `music\house`, "/"} {
			if strings.Contains(f.Name, banned) {
				t.Errorf("a path of this machine is in %q", f.Name)
			}
		}
	}
	folders, files := ix.Counts()
	if folders != 2 || files != 4 {
		t.Errorf("counts: %d folders, %d files", folders, files)
	}
}

// ADR-0002: a file is served only for a name that is in the index, exactly: nothing a peer sends is joined to a folder.
// FEAT-0001 R17.
func TestAFileIsFoundOnlyByAnExactNameOfTheIndex(t *testing.T) {
	ix := share.NewIndex()
	ix.Set(entries())
	path, f, ok := ix.Resolve(`Crates\Techno\Demo Artist - Loop.wav`)
	if !ok || path != `D:\music\techno\b1.wav` || f.Size != 50000000 {
		t.Fatalf("%q %+v %v", path, f, ok)
	}
	for _, name := range []string{
		`crates\techno\demo artist - loop.wav`,  // another case is another name
		`Crates\Techno\Demo Artist - Loop.wav `, // a space after
		`Crates\Techno\..\House\Acme - Demo One (Original Mix).mp3`,
		`Crates\..\..\Windows\win.ini`,
		`..\secret.txt`,
		`D:\music\techno\b1.wav`, // the place on this machine
		`Crates\Techno`,          // a folder is not a file
		`\server\share\x.mp3`,
		"Crates\\Techno\\Demo Artist - Loop.wav\x00.txt",
		"",
	} {
		if p, _, ok := ix.Resolve(name); ok {
			t.Errorf("%q was resolved to %q", name, p)
		}
	}
}

// FEAT-0001 R17.
func TestAnEntryThatClimbsOutOfItsFolderIsLeftOut(t *testing.T) {
	ix := share.NewIndex()
	n := ix.Set([]share.Entry{
		{Folder: "Crates", Rel: "../secret.txt", Path: "x"},
		{Folder: "Crates", Rel: "a/./b.mp3", Path: "x"},
		{Folder: "Crates", Rel: "a//b.mp3", Path: "x"},
		{Folder: "Crates", Rel: "", Path: "x"},
		{Folder: "", Rel: "b.mp3", Path: "x"},
		{Folder: "..", Rel: "b.mp3", Path: "x"},
		{Folder: "Crates", Rel: "ok.mp3", Path: ""},
		{Folder: "Crates", Rel: "fine.mp3", Path: "x"},
	})
	if n != 1 {
		t.Errorf("took %d entries, want only the one that is usable", n)
	}
	// a folder's name holds no separator, so it cannot name a deeper place
	if name, ok := share.Virtual(`Crates\Deep/er`, "a.mp3"); !ok || strings.Count(name, `\`) != 1 {
		t.Errorf("%q %v", name, ok)
	}
}

// FEAT-0001 R18.
func TestASearchMatchesEveryWordAnywhereInTheNameAndSkipsTheWordsWithAMinus(t *testing.T) {
	ix := share.NewIndex()
	ix.Set(entries())
	cases := []struct {
		q    string
		want int
	}{
		{"acme", 3},
		{"ACME demo", 3},
		{"acme -dub", 2},
		{"house flac", 1},
		{"demo -acme", 1},
		{"nothing here", 0},
		{"", 0},
		{"-acme", 0}, // a query with nothing to include is no way to list what is shared
		{"   ", 0},
		{"-", 0},
	}
	for _, c := range cases {
		if _, total := ix.Search(c.q, 100); total != c.want {
			t.Errorf("%q matched %d, want %d", c.q, total, c.want)
		}
	}
}

// FEAT-0001 R18.
func TestASearchStopsAtItsLimitAndSaysHowManyMatched(t *testing.T) {
	ix := share.NewIndex()
	ix.Set(entries())
	got, total := ix.Search("acme", 2)
	if len(got) != 2 || total != 3 {
		t.Errorf("%d returned of %d", len(got), total)
	}
	if got[0].Name > got[1].Name {
		t.Errorf("not in the order of their names: %q %q", got[0].Name, got[1].Name)
	}
}

// FEAT-0001 R19.
func TestSettingTheIndexAgainReplacesWhatWasSharedAndStopsSharingWhenGivenNothing(t *testing.T) {
	ix := share.NewIndex()
	ix.Set(entries())
	ix.Set(entries()[:1])
	if _, total := ix.Search("demo", 100); total != 1 {
		t.Errorf("%d", total)
	}
	if _, _, ok := ix.Resolve(`Archive\Acme - Old Demo.mp3`); ok {
		t.Error("a file that is no longer shared was still served")
	}
	ix.Set(nil)
	if f, n := ix.Counts(); f != 0 || n != 0 {
		t.Errorf("%d %d", f, n)
	}
	if _, total := ix.Search("acme", 100); total != 0 {
		t.Error("an index that shares nothing found something")
	}
}

// FEAT-0001 R19.
func TestAFoldersContentsAreItsFilesAndNothingOfAnotherFolderWithTheSamePrefix(t *testing.T) {
	ix := share.NewIndex()
	ix.Set(append(entries(), share.Entry{Folder: "Crates 2", Rel: "x.mp3", Path: "y"}))
	if got := ix.Folder(`Crates`); len(got) != 3 {
		t.Errorf("%d", len(got))
	}
	if got := ix.Folder(`Crates\House`); len(got) != 2 {
		t.Errorf("%d", len(got))
	}
	for _, name := range []string{"", `\`, `Crates\..`, `Nothing`, `D:\music`} {
		if got := ix.Folder(name); len(got) != 0 {
			t.Errorf("%q gave %d files", name, len(got))
		}
	}
}
