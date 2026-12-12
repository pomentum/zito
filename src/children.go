package src

import (
	"net"
	"sync"
	"time"

	"github.com/pomentum/zito/src/proto"
)

// The limits of the children this client takes in the distributed network (ADR-0005 part D).
const (
	childQueue = 64               // searches held for one child that reads slowly: past this they are dropped for that child
	childIdle  = 10 * time.Minute // a child that says nothing for this long is dropped
)

type child struct {
	conn net.Conn
	out  chan []byte
}

// tree is this client's place in the distributed network: its parent, its level and the root of its branch, and the children below it.
type tree struct {
	mu     sync.Mutex
	parent net.Conn
	level  uint32 // 0 when this client has no parent: it is a root
	root   string // the root of the branch, empty when this client is the root
	kids   map[*child]struct{}
}

func (t *tree) count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.kids)
}

func (t *tree) setParent(c net.Conn) {
	t.mu.Lock()
	t.parent = c
	t.mu.Unlock()
}

// reset drops the parent and every child, as the server orders.
func (t *tree) reset() {
	t.mu.Lock()
	p := t.parent
	kids := t.snapshot()
	t.mu.Unlock()
	if p != nil {
		p.Close()
	}
	for _, k := range kids {
		k.conn.Close()
	}
}

// lostParent makes this client a root: its children are told it is level 0, with its own name, so each is under a root again.
func (t *tree) lostParent(own string) {
	t.mu.Lock()
	t.parent = nil
	t.level = 0
	t.root = ""
	kids := t.snapshot()
	t.mu.Unlock()
	for _, k := range kids {
		k.push(proto.BranchLevel(0))
		k.push(proto.BranchRoot(own))
	}
}

func (t *tree) snapshot() []*child {
	out := make([]*child, 0, len(t.kids))
	for k := range t.kids {
		out = append(out, k)
	}
	return out
}

// push queues a frame for the child, which misses it when it is behind. A frame is never pushed after the child ended: see serveChild.
func (k *child) push(frame []byte) {
	select {
	case k.out <- frame:
	default:
	}
}

// forward gives a distributed message, with its length, to every child as it is.
func (t *tree) forward(frame []byte) {
	t.mu.Lock()
	for k := range t.kids {
		k.push(frame) // under the lock: serveChild removes the child under it before it closes the queue
	}
	t.mu.Unlock()
}

// childLimit is how many children this client takes: what the program allows, held under the server's rule when the program says how fast
// it uploads.
func (s *Session) childLimit() int {
	sh := s.cfg.Sharing
	if sh == nil || sh.Children <= 0 || s.cfg.Listen == "" {
		return 0
	}
	n := sh.Children
	if ratio := int(s.parentRatio.Load()); sh.UploadSpeed > 0 && ratio > 0 {
		if c := sh.UploadSpeed * 10 / (ratio * 1024); c < n {
			n = c
		}
	}
	return n
}

// fromParent takes a distributed message that came from the parent, or from the server when this client is a root. A search is answered and
// passed to every child as it is. The parent's place in the tree is kept, and the children are told this client's own.
func (s *Session) fromParent(payload []byte) {
	if r, isSearch, err := proto.ParseDistributedSearch(payload); err == nil && isSearch {
		s.answer(r)
		s.tree.forward(proto.Pack(payload))
		return
	}
	b, kind, err := proto.ParseBranch(payload)
	if err != nil || kind == 0 {
		return
	}
	t := &s.tree
	t.mu.Lock()
	defer t.mu.Unlock()
	var frame []byte
	if kind == 'l' {
		t.level = b.Level + 1
		frame = proto.BranchLevel(t.level)
	} else {
		t.root = b.Root
		frame = proto.BranchRoot(b.Root)
	}
	for k := range t.kids {
		k.push(frame)
	}
}

// serveChild takes a client that connected to be this client's child: it tells it its place in the tree, and passes on the searches it gets.
// The connection ends when the child's does, when it says nothing for childIdle, or when the session or the server orders it.
func (s *Session) serveChild(conn net.Conn) {
	limit := s.childLimit()
	t := &s.tree
	k := &child{conn: conn, out: make(chan []byte, childQueue)}
	t.mu.Lock()
	if limit == 0 || len(t.kids) >= limit {
		t.mu.Unlock()
		return
	}
	if t.kids == nil {
		t.kids = map[*child]struct{}{}
	}
	t.kids[k] = struct{}{}
	level, root := t.level, t.root
	t.mu.Unlock()
	done := make(chan struct{})
	defer func() {
		t.mu.Lock()
		delete(t.kids, k)
		close(k.out)
		t.mu.Unlock()
		<-done
	}()

	k.push(proto.BranchLevel(level))
	if level != 0 {
		k.push(proto.BranchRoot(root))
	}
	go func() {
		defer close(done)
		for f := range k.out {
			_ = conn.SetWriteDeadline(time.Now().Add(dialWait))
			if _, err := conn.Write(f); err != nil {
				conn.Close() // the read below ends, and the child is dropped
				for range k.out {
				}
				return
			}
		}
	}()
	for {
		_ = conn.SetReadDeadline(time.Now().Add(childIdle))
		if _, err := proto.ReadFrame(conn); err != nil {
			return // a child's own messages (its depth, a ping) change nothing here
		}
	}
}
