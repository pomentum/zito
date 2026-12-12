package zito_test

import (
	"bytes"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/proto"
)

// ADR-0003 and ADR-0002. Every connection here is to a stand-in on this machine, never to the Soulseek network.

// FEAT-0001 R3.
func TestAWrongPasswordIsAnErrLoginWithTheServersReason(t *testing.T) {
	srv := newServer(t, "right")
	_, err := zito.Open(context.Background(), zito.Config{Username: "acme-me", Password: "wrong", Server: srv.addr(), LoginWait: wait})
	var el zito.ErrLogin
	if !errors.As(err, &el) || el.Reason != "INVALIDPASS" {
		t.Fatalf("%v", err)
	}
}

// FEAT-0001 R3.
func TestTheLoginHasTheAccountTheVersionAndASumOfTheAccount(t *testing.T) {
	srv := newServer(t, "pw")
	s, err := zito.Open(context.Background(), zito.Config{Username: "acme-me", Password: "pw", Server: srv.addr(), LoginWait: wait})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, want := srv.next(t), proto.Login("acme-me", "pw"); !bytes.Equal(append(u32(uint32(len(got))), got...), want) {
		t.Fatalf("%x != %x", got, want)
	}
}

// FEAT-0001 R15.
func TestAClientThatSharesNothingSaysSoAndOneThatSharesSaysHowMuch(t *testing.T) {
	_, srv, _ := open(t, nil, "127.0.0.1:0")
	m := srv.nextCode(t, proto.CodeSharedFoldersFiles)
	if !bytes.Equal(m, append(u32(35), append(u32(0), u32(0)...)...)) {
		t.Errorf("%x", m)
	}
	s2, srv2, _ := open(t, &zito.Sharing{Index: demoIndex(t)}, "127.0.0.1:0")
	// the port the server is told is the port the session listens on
	m = srv2.nextCode(t, proto.CodeSetListenPort)
	if got := int(m[4]) | int(m[5])<<8; got != port(t, s2.Addr()) {
		t.Errorf("told port %d, listens on %s", got, s2.Addr())
	}
	// one shared folder, three files
	m = srv2.nextCode(t, proto.CodeSharedFoldersFiles)
	if !bytes.Equal(m, append(u32(35), append(u32(1), u32(3)...)...)) {
		t.Errorf("%x", m)
	}
}

func answerFrom(user string, token uint32, name string) []byte {
	raw, _ := proto.SearchResponse{Username: user, Token: token, FreeSlot: true, Files: []proto.File{{Name: name, Size: 10, Extension: "mp3"}}}.Marshal()
	return raw
}

// FEAT-0001 R4.
func TestASearchIsSentOnceWordedPlainlyAndItsAnswersArriveOverADirectConnection(t *testing.T) {
	s, srv, _ := open(t, nil, "127.0.0.1:0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := s.Search(ctx, "Acme - Demo (Original Mix) demo", 777)
	if err != nil {
		t.Fatal(err)
	}
	m := srv.nextCode(t, proto.CodeFileSearch)
	if !bytes.Equal(append(u32(uint32(len(m))), m...), proto.Search(777, "acme demo original mix")) {
		t.Fatalf("the search sent was %q", m)
	}
	// a user connects to the session and answers
	conn, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.Write(proto.PeerInit("some-user", "P"))
	conn.Write(answerFrom("some-user", 777, `Crates\Acme - Demo.mp3`))
	select {
	case r := <-ch:
		if r.Username != "some-user" || len(r.Files) != 1 || r.Files[0].Name != `Crates\Acme - Demo.mp3` {
			t.Fatalf("%+v", r)
		}
	case <-time.After(wait):
		t.Fatal("no answer arrived")
	}
	// an answer to another search is not given to this one
	conn.Write(answerFrom("some-user", 1, "x.mp3"))
	conn.Write(answerFrom("some-user", 777, "y.mp3"))
	if r := <-ch; r.Files[0].Name != "y.mp3" {
		t.Errorf("%+v", r)
	}
	cancel()
	select {
	case _, ok := <-ch:
		if ok {
			t.Error("an answer came after the search ended")
		}
	case <-time.After(wait):
		t.Error("the channel was not closed when the search ended")
	}
}

// FEAT-0001 R4.
func TestAnAnswerFromAUserWhoCouldNotBeReachedArrivesOverAConnectionTheServerAskedFor(t *testing.T) {
	s, srv, c := open(t, nil, "127.0.0.1:0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, _ := s.Search(ctx, "demo", 5)
	srv.nextCode(t, proto.CodeFileSearch)
	peer, _ := net.Listen("tcp", "127.0.0.1:0")
	defer peer.Close()
	got := make(chan []byte, 1)
	go func() {
		pc, err := peer.Accept()
		if err != nil {
			return
		}
		defer pc.Close()
		first, _ := proto.ReadFrame(pc)
		got <- first
		pc.Write(answerFrom("far-user", 5, "far.mp3"))
		time.Sleep(200 * time.Millisecond) // keeps the connection up while it is read
	}()
	pp := port(t, peer.Addr().String())
	c.Write(pack(u32(18), str("far-user"), str("P"), ip(127, 0, 0, 1), u32(uint32(pp)), u32(4242), []byte{0}, u32(0), u32(0)))
	select {
	case m := <-got:
		if !bytes.Equal(m, []byte{0, 0x92, 0x10, 0, 0}) { // PierceFirewall, token 4242
			t.Errorf("the first message was %x", m)
		}
	case <-time.After(wait):
		t.Fatal("the session did not connect to the user")
	}
	select {
	case r := <-ch:
		if r.Username != "far-user" {
			t.Errorf("%+v", r)
		}
	case <-time.After(wait):
		t.Fatal("no answer arrived")
	}
}

// FEAT-0001 R8.
func TestASearchThatHoldsAWordTheServerDropsIsNotSent(t *testing.T) {
	s, _, c := open(t, nil, "")
	c.Write(pack(u32(160), u32(2), str("secret phrase"), str("another")))
	deadline := time.After(wait)
	for len(s.Excluded()) == 0 {
		select {
		case <-deadline:
			t.Fatal("the phrases did not arrive")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if _, err := s.Search(context.Background(), "my Secret-Phrase mix", 1); err == nil {
		t.Error("a search with a dropped phrase was sent")
	}
	if _, err := s.Search(context.Background(), "   ---  ", 2); err == nil {
		t.Error("a search with no word was sent")
	}
}

// What strangers send to the listener never ends the session.
// FEAT-0001 R9.
func TestWhatAStrangerSendsToTheListenerDoesNotHarmTheSession(t *testing.T) {
	s, srv, _ := open(t, nil, "127.0.0.1:0")
	for _, junk := range [][]byte{
		{}, {1, 2, 3}, u32(0xffffffff), append(u32(0xffffff), 1, 2), pack([]byte{9}),
		append(pack([]byte{1}, str("u"), str("P"), u32(0)), pack(u32(9), []byte("not compressed"))...),
	} {
		c, err := net.Dial("tcp", s.Addr())
		if err != nil {
			t.Fatal(err)
		}
		c.Write(junk)
		c.Close()
	}
	if _, err := s.Search(context.Background(), "still works", 3); err != nil {
		t.Fatal(err)
	}
	srv.nextCode(t, proto.CodeFileSearch)
	if s.Err() != nil {
		t.Errorf("%v", s.Err())
	}
}

// FEAT-0001 R9.
func TestMorePeersThanTheLimitAreRefusedAndTheSessionLives(t *testing.T) {
	s, _, _ := open(t, nil, "127.0.0.1:0")
	var conns []net.Conn
	for i := 0; i < 200; i++ {
		c, err := net.Dial("tcp", s.Addr())
		if err != nil {
			break
		}
		conns = append(conns, c)
	}
	for _, c := range conns {
		c.Close()
	}
	if _, err := s.Search(context.Background(), "alive", 3); err != nil {
		t.Fatal(err)
	}
}

// FEAT-0001 R10.
func TestTheSessionEndsWhenTheServerHangsUpAndItsSearchesEnd(t *testing.T) {
	s, _, c := open(t, nil, "")
	ch, _ := s.Search(context.Background(), "demo", 9)
	c.Close()
	select {
	case _, ok := <-ch:
		if ok {
			t.Error("an answer came")
		}
	case <-time.After(wait):
		t.Fatal("a search did not end when the server hung up")
	}
	select {
	case <-s.Done():
	case <-time.After(wait):
		t.Fatal("the session did not end")
	}
	if s.Err() == nil || !strings.Contains(s.Err().Error(), "ended") {
		t.Errorf("%v", s.Err())
	}
}
