package zito_test

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/proto"
)

func searchBody(user string, token uint32, query string) []byte {
	return append([]byte{3}, append(u32(0), append(str(user), append(u32(token), str(query)...)...)...)...)
}

func asChild(t *testing.T, s *zito.Session, name string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.Write(proto.PeerInit(name, "D"))
	return c
}

// closed says the other side closed the connection and sent nothing more.
func closed(c net.Conn, within time.Duration) bool {
	c.SetReadDeadline(time.Now().Add(within))
	_, err := c.Read(make([]byte, 1))
	ne, isNet := err.(net.Error)
	return err != nil && !(isNet && ne.Timeout())
}

// afterServerMessages waits until the session has read what the fake server sent so far, by sending an admin message and waiting for its event.
func afterServerMessages(t *testing.T, s *zito.Session, c net.Conn) {
	t.Helper()
	c.Write(pack(u32(66), str("sync")))
	deadline := time.After(wait)
	for {
		select {
		case e := <-s.Events():
			if _, ok := e.(zito.AdminMessage); ok {
				return
			}
		case <-deadline:
			t.Fatal("the session read no message of the server")
		}
	}
}

// FEAT-0001 R32: a root tells its child level 0, and passes on the searches the server sends it, as they are.
func TestARootTakesAChildAndPassesOnTheSearchesTheServerSendsIt(t *testing.T) {
	s, srv, c := open(t, &zito.Sharing{Index: demoIndex(t), Children: 1}, "127.0.0.1:0")
	if m := srv.nextCode(t, proto.CodeAcceptChildren); m[4] != 1 {
		t.Errorf("the server was not told this client takes children: %x", m)
	}
	kid := asChild(t, s, "child-user")
	first := frame(t, kid)
	if first[0] != proto.CodeDistributedBranchLvl || len(first) != 5 || first[1] != 0 {
		t.Fatalf("the first message to a child was %x", first)
	}
	body := searchBody("far-user", 77, "loop")
	c.Write(pack(u32(proto.CodeEmbeddedMessage), body))
	got := frame(t, kid)
	if !bytes.Equal(got, body) {
		t.Fatalf("the child got %x, want the search as it came: %x", got, body)
	}
	if n := s.Stats().Children; n != 1 {
		t.Errorf("%d children", n)
	}
	// the limit is one: a second child is closed, with nothing sent
	second := asChild(t, s, "second-user")
	if !closed(second, wait) {
		t.Error("a second child was taken past the limit")
	}
}

// FEAT-0001 R32: a client with a parent passes on its parent's level, one deeper, and its branch's root, and the searches as they are.
func TestAClientWithAParentTellsItsChildrenTheirPlaceAndPassesOnTheSearches(t *testing.T) {
	s, srv, c := open(t, &zito.Sharing{Index: demoIndex(t), Children: 2}, "127.0.0.1:0")
	srv.nextCode(t, proto.CodeHaveNoParent)
	parent, _ := net.Listen("tcp", "127.0.0.1:0")
	defer parent.Close()
	conns := make(chan net.Conn, 1)
	go func() {
		if pc, err := parent.Accept(); err == nil {
			conns <- pc
		}
	}()
	c.Write(pack(u32(102), u32(1), str("parent-user"), ip(127, 0, 0, 1), u32(uint32(port(t, parent.Addr().String())))))
	var pc net.Conn
	select {
	case pc = <-conns:
	case <-time.After(wait):
		t.Fatal("no connection to the parent")
	}
	defer pc.Close()
	frame(t, pc) // its PeerInit
	early := asChild(t, s, "early-user")
	if f := frame(t, early); f[0] != proto.CodeDistributedBranchLvl || f[1] != 0 {
		t.Fatalf("%x", f)
	}
	// the parent says it is at level 2, in the branch of root-user
	pc.Write(proto.BranchLevel(2))
	pc.Write(proto.BranchRoot("root-user"))
	if f := frame(t, early); f[0] != proto.CodeDistributedBranchLvl || f[1] != 3 {
		t.Fatalf("an existing child was told %x, want level 3", f)
	}
	if f := frame(t, early); f[0] != proto.CodeDistributedBranchRoot {
		t.Fatalf("%x", f)
	} else if br, kind, err := proto.ParseBranch(f); err != nil || kind != 'r' || br.Root != "root-user" {
		t.Fatalf("%+v %v", br, err)
	}
	// a child that comes now is told the same
	late := asChild(t, s, "late-user")
	if f := frame(t, late); f[0] != proto.CodeDistributedBranchLvl || f[1] != 3 {
		t.Fatalf("a new child was told %x", f)
	}
	if f := frame(t, late); f[0] != proto.CodeDistributedBranchRoot {
		t.Fatalf("%x", f)
	}
	// a search from the parent goes to both, unchanged
	body := searchBody("far-user", 5, "demo")
	pc.Write(proto.Pack(body))
	for _, k := range []net.Conn{early, late} {
		if got := frame(t, k); !bytes.Equal(got, body) {
			t.Errorf("a child got %x", got)
		}
	}
	// when the parent is lost, every child is told this client is a root, with its own name
	pc.Close()
	for _, k := range []net.Conn{early, late} {
		if f := frame(t, k); f[0] != proto.CodeDistributedBranchLvl || f[1] != 0 {
			t.Errorf("%x", f)
		}
		f := frame(t, k)
		if br, kind, err := proto.ParseBranch(f); err != nil || kind != 'r' || br.Root != "acme-me" {
			t.Errorf("%+v %v", br, err)
		}
	}
}

// FEAT-0001 R32: the server's order to reset drops every child.
func TestTheServersOrderToResetTheDistributedNetworkDropsEveryChild(t *testing.T) {
	s, _, c := open(t, &zito.Sharing{Index: demoIndex(t), Children: 2}, "127.0.0.1:0")
	kid := asChild(t, s, "child-user")
	frame(t, kid)
	c.Write(pack(u32(proto.CodeResetDistributed)))
	if !closed(kid, wait) {
		t.Fatal("the child was kept after the reset")
	}
}

// FEAT-0001 R32: the server's speed rule caps the children when the program says how fast it uploads.
func TestTheServersSpeedRuleCapsTheChildrenWhenTheUploadSpeedIsKnown(t *testing.T) {
	s, _, c := open(t, &zito.Sharing{Index: demoIndex(t), Children: 5, UploadSpeed: 2048}, "127.0.0.1:0")
	c.Write(pack(u32(84), u32(10))) // ParentSpeedRatio: 2048 * 10 / (10 * 1024) = 2 children
	afterServerMessages(t, s, c)
	a, b := asChild(t, s, "a-user"), asChild(t, s, "b-user")
	frame(t, a)
	frame(t, b)
	if !closed(asChild(t, s, "c-user"), wait) {
		t.Error("a third child was taken past the server's rule")
	}
}

// FEAT-0001 R32: a client that takes no children (the default) tells the server so, and closes a child that asks.
func TestAClientWithNoChildrenSettingTakesNoChild(t *testing.T) {
	s, srv, _ := open(t, &zito.Sharing{Index: demoIndex(t)}, "127.0.0.1:0")
	if m := srv.nextCode(t, proto.CodeAcceptChildren); m[4] != 0 {
		t.Errorf("%x", m)
	}
	if !closed(asChild(t, s, "child-user"), 2*time.Second) {
		t.Error("a child was taken")
	}
}
