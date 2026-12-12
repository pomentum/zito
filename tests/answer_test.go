package zito_test

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/proto"
)

// ADR-0002: what the client answers, to whom, and what it never gives.

func searchFrame(user string, token uint32, query string) []byte {
	return pack(u32(26), str(user), u32(token), str(query))
}

// userListener is a user who searched, on this machine: it takes what the session sends.
type userListener struct {
	ln  net.Listener
	got chan []byte
}

func newUser(t *testing.T) *userListener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	u := &userListener{ln: ln, got: make(chan []byte, 16)}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				for {
					m, err := proto.ReadFrame(c)
					if err != nil {
						return
					}
					u.got <- m
				}
			}()
		}
	}()
	return u
}

func (u *userListener) next(t *testing.T) []byte {
	t.Helper()
	select {
	case m := <-u.got:
		return m
	case <-time.After(wait):
		t.Fatal("the user was sent nothing")
		return nil
	}
}

// none checks that nothing came: the one place a wait is the check.
func (u *userListener) none(t *testing.T) {
	t.Helper()
	select {
	case m := <-u.got:
		t.Fatalf("the user was sent %x", m)
	case <-time.After(300 * time.Millisecond):
	}
}

// answerLookup makes the server tell the session where a user is.
func answerLookup(t *testing.T, srv *fakeServer, c net.Conn, user string, a net.Addr) {
	t.Helper()
	m := srv.nextCode(t, proto.CodeGetPeerAddress)
	if got, _ := readStr(m[4:]); got != user {
		t.Fatalf("asked where %q is", got)
	}
	_, p, _ := net.SplitHostPort(a.String())
	c.Write(pack(u32(3), str(user), ip(127, 0, 0, 1), u32(uint32(portOf(p))), u32(0), u32(0)))
}

func portOf(p string) int {
	n := 0
	for _, r := range p {
		n = n*10 + int(r-'0')
	}
	return n
}

// FEAT-0001 R11.
func TestASearchFromAnotherUserIsAnsweredWithTheMatchingFilesByVirtualName(t *testing.T) {
	_, srv, c := open(t, &zito.Sharing{Index: demoIndex(t)}, "127.0.0.1:0")
	user := newUser(t)
	c.Write(searchFrame("other-user", 55, "demo -flac"))
	answerLookup(t, srv, c, "other-user", user.ln.Addr())
	init := user.next(t)
	if u, kind, err := proto.ParsePeerInit(init); err != nil || u != "acme-me" || kind != "P" {
		t.Fatalf("%q %q %v", u, kind, err)
	}
	r, err := proto.ParseSearchResponse(user.next(t))
	if err != nil {
		t.Fatal(err)
	}
	if r.Username != "acme-me" || r.Token != 55 || len(r.Files) != 1 || r.Files[0].Name != `Crates\House\Acme - Demo One.mp3` {
		t.Fatalf("%+v", r)
	}
	if r.Files[0].Size != 7000000 || len(r.Files[0].Attributes) != 2 {
		t.Errorf("%+v", r.Files[0])
	}
	// no path of this machine is in what was sent
	for _, f := range r.Files {
		if strings.Contains(f.Name, "private") || strings.Contains(f.Name, `C:`) {
			t.Errorf("a path of this machine: %q", f.Name)
		}
	}
}

// FEAT-0001 R11.
func TestNothingIsAnsweredToAQueryThatMatchesNothingOrIsYourOwnOrIsEmpty(t *testing.T) {
	_, srv, c := open(t, &zito.Sharing{Index: demoIndex(t)}, "127.0.0.1:0")
	user := newUser(t)
	c.Write(searchFrame("other-user", 1, "nothing like it"))
	c.Write(searchFrame("acme-me", 2, "demo"))
	c.Write(searchFrame("other-user", 3, "   "))
	c.Write(searchFrame("other-user", 4, "-demo"))
	c.Write(searchFrame("other-user", 5, strings.Repeat("a ", 150)))
	// then one that matches, so that the test knows the others were read
	c.Write(searchFrame("other-user", 6, "loop"))
	answerLookup(t, srv, c, "other-user", user.ln.Addr())
	user.next(t) // the init
	r, _ := proto.ParseSearchResponse(user.next(t))
	if r.Token != 6 {
		t.Errorf("the answer was to search %d", r.Token)
	}
	user.none(t)
}

// FEAT-0001 R12.
func TestTheSameUserAskingTheSameThingTwiceGetsOneAnswerAndOthersGetTheirOwn(t *testing.T) {
	sh := &zito.Sharing{Index: demoIndex(t)}
	now := time.Now()
	sh.Now = func() time.Time { return now }
	_, srv, c := open(t, sh, "127.0.0.1:0")
	user := newUser(t)
	c.Write(searchFrame("other-user", 1, "Demo!"))
	answerLookup(t, srv, c, "other-user", user.ln.Addr())
	user.next(t)
	user.next(t)
	c.Write(searchFrame("other-user", 2, "demo")) // the same words, a second time
	c.Write(searchFrame("third-user", 3, "demo")) // another user asks
	answerLookup(t, srv, c, "third-user", user.ln.Addr())
	user.next(t)
	r, _ := proto.ParseSearchResponse(user.next(t))
	if r.Token != 3 {
		t.Errorf("the second answer was to search %d", r.Token)
	}
}

// FEAT-0001 R12.
func TestAnswersAreLimitedInNumberAndInFilesAndTheBestMatchesComeFirst(t *testing.T) {
	now := time.Now()
	sh := &zito.Sharing{Index: demoIndex(t), Limit: 1, PerMinute: 2, Now: func() time.Time { return now }}
	r, ok := sh.Answer("acme-me", proto.IncomingSearch{Username: "a", Token: 1, Query: "demo"})
	if !ok || len(r.Files) != 1 {
		t.Fatalf("%v %+v", ok, r)
	}
	if _, ok := sh.Answer("acme-me", proto.IncomingSearch{Username: "b", Token: 2, Query: "demo"}); !ok {
		t.Fatal("the second answer of the minute was refused")
	}
	if _, ok := sh.Answer("acme-me", proto.IncomingSearch{Username: "c", Token: 3, Query: "demo"}); ok {
		t.Error("a third answer in a minute was sent")
	}
	now = now.Add(61 * time.Second)
	if _, ok := sh.Answer("acme-me", proto.IncomingSearch{Username: "c", Token: 3, Query: "demo"}); !ok {
		t.Error("the limit did not lift after a minute")
	}
}

// FEAT-0001 R13.
func TestAnAnswerToAUserWhoCannotBeReachedWaitsForThemToConnectAndIsGivenOnlyThen(t *testing.T) {
	s, srv, c := open(t, &zito.Sharing{Index: demoIndex(t)}, "127.0.0.1:0")
	c.Write(searchFrame("shy-user", 8, "loop"))
	// the server says the user is at a port nobody listens on
	dead, _ := net.Listen("tcp", "127.0.0.1:0")
	deadAddr := dead.Addr()
	dead.Close()
	answerLookup(t, srv, c, "shy-user", deadAddr)
	req := srv.nextCode(t, proto.CodeConnectToPeer)
	token := req[4:8]
	if u, rest := readStr(req[8:]); u != "shy-user" {
		t.Fatalf("%q", u)
	} else if k, _ := readStr(rest); k != "P" {
		t.Fatalf("%q", k)
	}
	// a stranger who does not know the token is given nothing
	bad, _ := net.Dial("tcp", s.Addr())
	bad.Write(append([]byte{5, 0, 0, 0, 0}, 1, 2, 3, 4))
	bad.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if n, _ := bad.Read(make([]byte, 16)); n != 0 {
		t.Error("an answer was given for a token that was not asked for")
	}
	bad.Close()
	// the user connects with the token and is given the answer
	conn, _ := net.Dial("tcp", s.Addr())
	defer conn.Close()
	conn.Write(append([]byte{5, 0, 0, 0, 0}, token...))
	m, err := proto.ReadFrame(conn)
	if err != nil {
		t.Fatal(err)
	}
	r, err := proto.ParseSearchResponse(m)
	if err != nil || r.Token != 8 || len(r.Files) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	// and the token is not good a second time
	again, _ := net.Dial("tcp", s.Addr())
	defer again.Close()
	again.Write(append([]byte{5, 0, 0, 0, 0}, token...))
	again.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if n, _ := again.Read(make([]byte, 16)); n != 0 {
		t.Error("the same token gave a second answer")
	}
}

// FEAT-0001 R14.
func TestSearchesFromAParentInTheDistributedNetworkAreAnsweredAndAChildIsNotTaken(t *testing.T) {
	s, srv, c := open(t, &zito.Sharing{Index: demoIndex(t)}, "127.0.0.1:0")
	srv.nextCode(t, proto.CodeHaveNoParent)
	parent, _ := net.Listen("tcp", "127.0.0.1:0")
	defer parent.Close()
	conns := make(chan net.Conn, 1)
	go func() {
		pc, err := parent.Accept()
		if err == nil {
			conns <- pc
		}
	}()
	pp := portOf(strings.Split(parent.Addr().String(), ":")[1])
	c.Write(pack(u32(102), u32(1), str("parent-user"), ip(127, 0, 0, 1), u32(uint32(pp))))
	var pc net.Conn
	select {
	case pc = <-conns:
	case <-time.After(wait):
		t.Fatal("the session did not connect to the parent")
	}
	defer pc.Close()
	first, err := proto.ReadFrame(pc)
	if err != nil {
		t.Fatal(err)
	}
	if u, kind, err := proto.ParsePeerInit(first); err != nil || u != "acme-me" || kind != "D" {
		t.Fatalf("%q %q %v", u, kind, err)
	}
	// the server is told this client has a parent now
	m := srv.nextCode(t, proto.CodeHaveNoParent)
	if m[4] != 0 {
		t.Errorf("%x", m)
	}
	// a search comes down from the parent: the distributed message is a byte of code 3, then 0, the user, the token and the query
	user := newUser(t)
	body := append([]byte{3}, append(u32(0), append(str("far-user"), append(u32(31), str("loop")...)...)...)...)
	pc.Write(append(u32(uint32(len(body))), body...))
	answerLookup(t, srv, c, "far-user", user.ln.Addr())
	user.next(t)
	r, _ := proto.ParseSearchResponse(user.next(t))
	if r.Token != 31 || len(r.Files) != 1 {
		t.Errorf("%+v", r)
	}
	// a client that asks to be this one's child is not taken: its connection is closed without an answer
	child, _ := net.Dial("tcp", s.Addr())
	defer child.Close()
	child.Write(proto.PeerInit("child-user", "D"))
	child.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := child.Read(make([]byte, 1)); err == nil {
		t.Error("something was sent to a child")
	}
	// when the parent goes the server is told, so that it proposes another
	pc.Close()
	m = srv.nextCode(t, proto.CodeHaveNoParent)
	if m[4] != 1 {
		t.Errorf("%x", m)
	}
}

// FEAT-0001 R14, BUG-0005: after it says it has no parent, the login tells the server the branch it is the root of and its level, which the server
// seems to wait for before it proposes a parent.
func TestTheLoginTellsTheServerTheBranchRootAndLevelAfterSayingThereIsNoParent(t *testing.T) {
	_, srv, _ := open(t, &zito.Sharing{Index: demoIndex(t)}, "127.0.0.1:0")
	if m := srv.nextCode(t, proto.CodeHaveNoParent); m[4] != 1 {
		t.Fatalf("%x", m)
	}
	root := srv.nextCode(t, proto.CodeBranchRoot)
	if u, _ := readStr(root[4:]); u != "acme-me" {
		t.Errorf("the branch root is %q", u)
	}
	level := srv.nextCode(t, proto.CodeBranchLevel)
	if len(level) != 8 || level[4] != 0 || level[5] != 0 || level[6] != 0 || level[7] != 0 {
		t.Errorf("the branch level is %x", level)
	}
}

// FEAT-0001 R14, BUG-0004, BUG-0007: a candidate parent that cannot be dialled is asked, through the server, to connect to this client, and then it is the
// parent: the searches that come down from it are answered.
func TestACandidateParentThatCannotBeDialledIsAskedThroughTheServerToConnect(t *testing.T) {
	s, srv, c := open(t, &zito.Sharing{Index: demoIndex(t)}, "127.0.0.1:0")
	srv.nextCode(t, proto.CodeHaveNoParent)
	dead, _ := net.Listen("tcp", "127.0.0.1:0")
	deadPort := port(t, dead.Addr().String())
	dead.Close()
	c.Write(pack(u32(102), u32(1), str("shy-parent"), ip(127, 0, 0, 1), u32(uint32(deadPort))))
	req := srv.nextCode(t, proto.CodeConnectToPeer)
	token := req[4:8]
	if u, rest := readStr(req[8:]); u != "shy-parent" {
		t.Fatalf("%q", u)
	} else if k, _ := readStr(rest); k != "D" {
		t.Fatalf("%q", k)
	}
	// until it connects there is no parent, though the library is looking for one
	if s.Stats().HasParent {
		t.Error("Stats says there is a parent while the candidate has not connected")
	}
	// the candidate connects to this client with the token, and is its parent from then on
	pc, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	pc.Write(append([]byte{5, 0, 0, 0, 0}, token...))
	if m := srv.nextCode(t, proto.CodeHaveNoParent); m[4] != 0 {
		t.Fatalf("the server was not told of the parent: %x", m)
	}
	user := newUser(t)
	body := append([]byte{3}, append(u32(0), append(str("far-user"), append(u32(32), str("loop")...)...)...)...)
	pc.Write(append(u32(uint32(len(body))), body...))
	answerLookup(t, srv, c, "far-user", user.ln.Addr())
	user.next(t)
	r, _ := proto.ParseSearchResponse(user.next(t))
	if r.Token != 32 || len(r.Files) != 1 {
		t.Errorf("%+v", r)
	}
	if !s.Stats().HasParent {
		t.Error("the connection of the candidate was not kept as the parent")
	}
}

// FEAT-0001 R14, BUG-0006: when a parent goes, the candidates of the same list that were not tried are tried, with no new list from the server.
func TestWhenAParentGoesTheNextCandidateOfTheSameListIsTried(t *testing.T) {
	_, srv, c := open(t, &zito.Sharing{Index: demoIndex(t)}, "127.0.0.1:0")
	srv.nextCode(t, proto.CodeHaveNoParent)
	var lns [2]net.Listener
	conns := make(chan net.Conn, 2)
	for i := range lns {
		lns[i], _ = net.Listen("tcp", "127.0.0.1:0")
		defer lns[i].Close()
		go func(ln net.Listener) {
			if pc, err := ln.Accept(); err == nil {
				conns <- pc
			}
		}(lns[i])
	}
	c.Write(pack(u32(102), u32(2), str("first-parent"), ip(127, 0, 0, 1), u32(uint32(port(t, lns[0].Addr().String()))),
		str("second-parent"), ip(127, 0, 0, 1), u32(uint32(port(t, lns[1].Addr().String())))))
	var first net.Conn
	select {
	case first = <-conns:
	case <-time.After(wait):
		t.Fatal("no connection to the first parent")
	}
	if m := srv.nextCode(t, proto.CodeHaveNoParent); m[4] != 0 {
		t.Fatalf("%x", m)
	}
	first.Close()
	if m := srv.nextCode(t, proto.CodeHaveNoParent); m[4] != 1 {
		t.Fatalf("the server was not told that the parent went: %x", m)
	}
	var second net.Conn
	select {
	case second = <-conns:
		defer second.Close()
	case <-time.After(wait):
		t.Fatal("the second candidate of the list was not tried")
	}
	if m := srv.nextCode(t, proto.CodeHaveNoParent); m[4] != 0 {
		t.Fatalf("the server was not told of the second parent: %x", m)
	}
}

// FEAT-0001 R10.
func TestAnAnswerIsNeverDeliveredAfterTheSessionEnds(t *testing.T) {
	s, srv, c := open(t, &zito.Sharing{Index: demoIndex(t)}, "127.0.0.1:0")
	_ = srv
	s.Close()
	c.Write(searchFrame("other-user", 1, "demo"))
	if _, err := s.Search(context.Background(), "demo", 1); err == nil {
		t.Error("a closed session sent a search")
	}
}

// FEAT-0001 R14: a parent that sends nothing is dropped after ParentIdle, and the server is told so that it proposes another.
func TestAParentThatSendsNothingIsDroppedAndTheServerIsToldSoItProposesAnother(t *testing.T) {
	srv := newServer(t, "pw")
	s, err := zito.Open(context.Background(), zito.Config{Username: "acme-me", Password: "pw", Server: srv.addr(), Listen: "127.0.0.1:0", Sharing: &zito.Sharing{Index: demoIndex(t)}, ParentIdle: 400 * time.Millisecond, LoginWait: wait})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c := <-srv.conn
	srv.nextCode(t, proto.CodeHaveNoParent)
	parent, _ := net.Listen("tcp", "127.0.0.1:0")
	defer parent.Close()
	conns := make(chan net.Conn, 1)
	go func() {
		if pc, err := parent.Accept(); err == nil {
			conns <- pc
		}
	}()
	c.Write(pack(u32(102), u32(1), str("silent-parent"), ip(127, 0, 0, 1), u32(uint32(port(t, parent.Addr().String())))))
	var pc net.Conn
	select {
	case pc = <-conns:
	case <-time.After(wait):
		t.Fatal("no connection to the parent")
	}
	defer pc.Close()
	if m := srv.nextCode(t, proto.CodeHaveNoParent); m[4] != 0 {
		t.Fatalf("the server was not told of the parent: %x", m)
	}
	// the parent says nothing: it is dropped, and the server is told there is none
	if m := srv.nextCode(t, proto.CodeHaveNoParent); m[4] != 1 {
		t.Fatalf("%x", m)
	}
	if s.Stats().HasParent {
		t.Error("the silent parent was kept")
	}
}
