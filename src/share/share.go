// Package share is the code of github.com/pomentum/zito/share, which forwards every name exported here (ADR-0001).
package share

import (
	"sort"
	"strings"
	"sync/atomic"
)

// Entry is one file to share. Folder is the name the person gave the folder, Rel the place of the file under it, with `/` or `\`, and Path
// where the file is on this machine. Path is held and never shown.
type Entry struct {
	Folder string
	Rel    string
	Path   string
	Size   uint64
	// Attributes of the sound, when they are known: zero is unknown.
	BitRate    uint32 // kbps
	Length     uint32 // seconds
	SampleRate uint32 // Hz
	BitDepth   uint32 // bits
}

// File is a file as a peer sees it.
type File struct {
	Name       string // the virtual path
	Size       uint64
	Extension  string // without a dot, lower case
	BitRate    uint32
	Length     uint32
	SampleRate uint32
	BitDepth   uint32
}

type item struct {
	file  File
	path  string
	words string // the virtual path, lower case, for matching
}

// Index is the files being shared. It is replaced whole by Set and read by many: a search and a transfer see one version or the next.
type Index struct {
	cur atomic.Pointer[snapshot]
}

type snapshot struct {
	items   []item
	byName  map[string]int
	folders int
}

// NewIndex makes an index that shares nothing.
func NewIndex() *Index {
	ix := &Index{}
	ix.cur.Store(&snapshot{byName: map[string]int{}})
	return ix
}

// Set replaces what is shared. An entry whose folder name or place is unusable (empty, or holding a part that is empty, `.` or `..`) is left
// out, and so is a second entry with the same virtual path. It says how many entries it took.
func (ix *Index) Set(entries []Entry) int {
	s := &snapshot{byName: make(map[string]int, len(entries))}
	folders := map[string]bool{}
	for _, e := range entries {
		name, ok := Virtual(e.Folder, e.Rel)
		if !ok || e.Path == "" {
			continue
		}
		if _, dup := s.byName[name]; dup {
			continue
		}
		s.byName[name] = len(s.items)
		s.items = append(s.items, item{
			file: File{Name: name, Size: e.Size, Extension: extensionOf(name), BitRate: e.BitRate, Length: e.Length, SampleRate: e.SampleRate, BitDepth: e.BitDepth},
			path: e.Path, words: strings.ToLower(name),
		})
		folders[strings.ToLower(e.Folder)] = true
	}
	s.folders = len(folders)
	sort.SliceStable(s.items, func(i, j int) bool { return s.items[i].file.Name < s.items[j].file.Name })
	for i, it := range s.items {
		s.byName[it.file.Name] = i
	}
	ix.cur.Store(s)
	return len(s.items)
}

// Counts says how many folders and files are shared: the numbers a client tells the server.
func (ix *Index) Counts() (folders, files int) {
	s := ix.snap()
	return s.folders, len(s.items)
}

// Virtual makes the virtual path of a file from its folder's name and its place under the folder. It refuses an empty name, and a part that is
// empty, `.` or `..`, so no virtual path climbs out of its folder. A folder's name holds no separator of its own.
func Virtual(folder, rel string) (string, bool) {
	folder = strings.TrimSpace(strings.NewReplacer("\\", "-", "/", "-").Replace(folder))
	if folder == "" || folder == "." || folder == ".." {
		return "", false
	}
	parts := strings.Split(strings.ReplaceAll(rel, "/", "\\"), "\\")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsRune(p, 0) {
			return "", false
		}
	}
	return folder + "\\" + strings.Join(parts, "\\"), true
}

// Resolve gives the file on this machine that a virtual path names, only if the path is in the index, exactly as it is there.
func (ix *Index) Resolve(virtual string) (path string, f File, ok bool) {
	s := ix.snap()
	i, found := s.byName[virtual]
	if !found {
		return "", File{}, false
	}
	return s.items[i].path, s.items[i].file, true
}

// Search gives the shared files a query matches, in the order of their names, and at most limit of them. A query is words: a file matches
// when its virtual path holds every word, in any case, and none of the words that begin with `-`. A query with no word to include matches
// nothing. A short word can still match a great many names, so a search is not a promise that what is shared stays unlisted: the limit is what bounds an answer. A limit of 0 or less means no limit. total is how many matched, counted past the limit.
func (ix *Index) Search(query string, limit int) (matches []File, total int) {
	var want, not []string
	for _, w := range strings.Fields(strings.ToLower(query)) {
		if strings.HasPrefix(w, "-") {
			if len(w) > 1 {
				not = append(not, w[1:])
			}
			continue
		}
		want = append(want, w)
	}
	if len(want) == 0 {
		return nil, 0
	}
	s := ix.snap()
next:
	for _, it := range s.items {
		for _, w := range want {
			if !strings.Contains(it.words, w) {
				continue next
			}
		}
		for _, w := range not {
			if strings.Contains(it.words, w) {
				continue next
			}
		}
		total++
		if limit <= 0 || len(matches) < limit {
			matches = append(matches, it.file)
		}
	}
	return matches, total
}

// Folder gives the shared files whose virtual path begins with a folder's virtual path, as a peer asks for a folder's contents. A peer's
// folder that is not in the index gives none.
func (ix *Index) Folder(virtual string) []File {
	virtual = strings.TrimRight(virtual, "\\")
	if virtual == "" {
		return nil
	}
	prefix := virtual + "\\"
	var out []File
	for _, it := range ix.snap().items {
		if strings.HasPrefix(it.file.Name, prefix) {
			out = append(out, it.file)
		}
	}
	return out
}

func extensionOf(name string) string {
	base := name[strings.LastIndex(name, "\\")+1:]
	if i := strings.LastIndex(base, "."); i > 0 && i < len(base)-1 {
		return strings.ToLower(base[i+1:])
	}
	return ""
}

// snap is the index as it is now. An Index that was not made by NewIndex is an empty one, and does not panic.
func (ix *Index) snap() *snapshot {
	if s := ix.cur.Load(); s != nil {
		return s
	}
	return &snapshot{byName: map[string]int{}}
}

// Directory is a shared folder, as a peer that browses sees it: its virtual path, and the files in it, each named by its name in the folder.
type Directory struct {
	Path  string
	Files []File
}

// Directories gives every folder that holds a shared file, in the order of their paths. A file's Name in a Directory is its name in the
// folder, with no path. A folder with no file of its own is not listed.
func (ix *Index) Directories() []Directory {
	var out []Directory
	idx := map[string]int{}
	for _, it := range ix.snap().items { // the items are in the order of their names
		cut := strings.LastIndex(it.file.Name, "\\")
		dir, base := it.file.Name[:cut], it.file.Name[cut+1:]
		i, ok := idx[dir]
		if !ok {
			i = len(out)
			idx[dir] = i
			out = append(out, Directory{Path: dir})
		}
		f := it.file
		f.Name = base
		out[i].Files = append(out[i].Files, f)
	}
	return out
}

// Contents gives the files that are directly in a folder, named by their name in the folder, or none if the folder holds no shared file.
func (ix *Index) Contents(folder string) Directory {
	folder = strings.TrimRight(folder, "\\")
	d := Directory{Path: folder}
	if folder == "" {
		return d
	}
	for _, it := range ix.snap().items {
		cut := strings.LastIndex(it.file.Name, "\\")
		if it.file.Name[:cut] == folder {
			f := it.file
			f.Name = it.file.Name[cut+1:]
			d.Files = append(d.Files, f)
		}
	}
	return d
}
