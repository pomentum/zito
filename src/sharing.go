package src

import (
	"strings"
	"sync"
	"time"

	"github.com/pomentum/zito/src/proto"
	"github.com/pomentum/zito/src/share"
)

// Sharing is what lets the client answer a search from the files a person chose to share (ADR-0002). A client with no Sharing
// answers nothing and tells the server it shares nothing.
//
// Answering costs the network and this machine something, and a client that floods is the one that gets banned, so the answers are limited
// four ways: one answer holds at most Limit files, in the order of their names; the same user asking the same thing within a minute gets one
// answer; at most PerMinute answers go out in a minute; and a query that is empty or too long gets none.
type Sharing struct {
	Index *share.Index
	// Limit is how many files one answer holds, 150 when 0. PerMinute is how many answers go out in a minute at most, 30 when 0.
	Limit, PerMinute int
	Now              func() time.Time

	// UploadSlots is how many files are sent at once, 2 when 0. UploadRate is the most bytes a second one upload sends, with no cap when 0.
	UploadSlots int
	UploadRate  int
	// Children is the most clients this one takes as its children in the distributed network, none when 0. The server's rule caps it when
	// UploadSpeed, this client's upload speed in bytes a second, is given: speed / ((ratio / 10) * 1024). A client with children needs Config.Listen.
	Children    int
	UploadSpeed int
	// Description and Picture are what a peer sees when it asks for this user's info. Picture is at most proto.MaxPicture bytes.
	Description string
	Picture     []byte

	mu   sync.Mutex
	sent []time.Time
	seen map[string]time.Time
}

// maxQuery is the longest query that is answered, in bytes.
const maxQuery = 200

func (s *Sharing) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Counts says how many folders and files are shared, for the server.
func (s *Sharing) Counts() (folders, files int) {
	if s == nil || s.Index == nil {
		return 0, 0
	}
	return s.Index.Counts()
}

// Answer makes the answer to a search, or says there is none to send. The answer names files by their virtual path and holds no path of this
// machine.
func (s *Sharing) Answer(own string, req proto.IncomingSearch) (proto.SearchResponse, bool) {
	if s == nil || s.Index == nil || req.Username == "" || strings.EqualFold(req.Username, own) || !plainName(req.Username) {
		return proto.SearchResponse{}, false
	}
	q := Query(req.Query)
	if q == "" || len(req.Query) > maxQuery {
		return proto.SearchResponse{}, false
	}
	limit, perMinute := s.Limit, s.PerMinute
	if limit <= 0 {
		limit = 150
	}
	limit = min(limit, proto.MaxFiles) // an answer longer than the protocol reads would fail to send
	if perMinute <= 0 {
		perMinute = 30
	}
	// the same user asking the same thing again, which the distributed network does when a search reaches a client by two ways
	key := strings.ToLower(req.Username) + "\x00" + q
	s.mu.Lock()
	now := s.now()
	if t, ok := s.seen[key]; ok && now.Sub(t) < time.Minute {
		s.mu.Unlock()
		return proto.SearchResponse{}, false
	}
	// the minute's budget is looked at before the scan, so that a flood of searches costs a count and not a pass over every file
	if len(s.recent(now)) >= perMinute {
		s.mu.Unlock()
		return proto.SearchResponse{}, false
	}
	s.mu.Unlock()

	files, _ := s.Index.Search(q, limit) // q keeps the words the user excluded
	if len(files) == 0 {
		return proto.SearchResponse{}, false
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now = s.now()
	// the same user and words may have been answered while this one scanned: by the server and by the parent at once
	if t, ok := s.seen[key]; ok && now.Sub(t) < time.Minute {
		return proto.SearchResponse{}, false
	}
	if len(s.recent(now)) >= perMinute {
		return proto.SearchResponse{}, false
	}
	s.sent = append(s.sent, now)
	if s.seen == nil {
		s.seen = map[string]time.Time{}
	}
	if len(s.seen) > 2000 {
		for k, t := range s.seen {
			if now.Sub(t) >= time.Minute {
				delete(s.seen, k)
			}
		}
	}
	s.seen[key] = now

	out := proto.SearchResponse{Username: own, Token: req.Token, FreeSlot: true, Files: make([]proto.File, 0, len(files))}
	for _, f := range files {
		out.Files = append(out.Files, wireFile(f))
	}
	return out, true
}

// recent drops the answers sent more than a minute ago and gives those of the last minute. The caller holds the lock.
func (s *Sharing) recent(now time.Time) []time.Time {
	keep := s.sent[:0]
	for _, t := range s.sent {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	s.sent = keep
	return keep
}

// maxName is the longest user name taken from a search. Soulseek names are short; a longer one is not a user.
const maxName = 64

// plainName says a name can be one a user has: not too long and with no control character. A name is sent back to the server as it came.
func plainName(name string) bool {
	if len(name) > maxName {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// wireFile makes the protocol's file of a shared one, with the attributes it has.
func wireFile(f share.File) proto.File {
	pf := proto.File{Name: f.Name, Size: f.Size, Extension: f.Extension}
	add := func(code, v uint32) {
		if v > 0 {
			pf.Attributes = append(pf.Attributes, proto.Attribute{Code: code, Value: v})
		}
	}
	add(proto.AttrBitRate, f.BitRate)
	add(proto.AttrLength, f.Length)
	add(proto.AttrSampleRate, f.SampleRate)
	add(proto.AttrBitDepth, f.BitDepth)
	return pf
}

func wireDir(d share.Directory) proto.Directory {
	out := proto.Directory{Path: d.Path}
	for _, f := range d.Files {
		out.Files = append(out.Files, wireFile(f))
	}
	return out
}

// slots is how many uploads run at once.
func (s *Sharing) slots() int {
	if s == nil || s.UploadSlots <= 0 {
		return 2
	}
	return s.UploadSlots
}
