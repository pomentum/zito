package zito_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/proto"
	"github.com/pomentum/zito/share"
)

// FEAT-0001 R22: what a stranger or a slow network sends must not cost the program more than the limits say.

// FEAT-0001 R22. A length with nothing after it holds no memory: the body is read as it arrives.
func TestAFrameThatAnnouncesALotAndSendsNothingHoldsNoMemory(t *testing.T) {
	head := make([]byte, 4)
	binary.LittleEndian.PutUint32(head, proto.MaxFrame)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, err := proto.ReadFrame(bytes.NewReader(append(head, 1, 2, 3)))
	runtime.ReadMemStats(&after)
	if !errors.Is(err, proto.ErrShort) {
		t.Fatalf("%v", err)
	}
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 1<<20 {
		t.Errorf("a frame of 3 bytes that announced %d took %d bytes of memory", proto.MaxFrame, grew)
	}
}

// FEAT-0001 R22. A timeout is said to be a timeout, not a short message.
func TestAFrameThatTimesOutSaysSoAndIsNotShort(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	go func() {
		head := make([]byte, 4)
		binary.LittleEndian.PutUint32(head, 100)
		b.Write(head)
	}()
	_ = a.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	_, err := proto.ReadFrame(a)
	var ne net.Error
	if err == nil || errors.Is(err, proto.ErrShort) || !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatalf("%v", err)
	}
}

// FEAT-0001 R22. An index that NewIndex did not make is an empty one.
func TestAnIndexNobodyMadeIsEmptyAndDoesNotPanic(t *testing.T) {
	ix := &share.Index{}
	if f, n := ix.Counts(); f != 0 || n != 0 {
		t.Errorf("%d, %d", f, n)
	}
	if got, total := ix.Search("anything", 10); len(got) != 0 || total != 0 {
		t.Errorf("%v %d", got, total)
	}
	if _, _, ok := ix.Resolve("a/b"); ok {
		t.Error("resolved a file of an empty index")
	}
	if got := ix.Folder("a"); len(got) != 0 {
		t.Errorf("%v", got)
	}
	var sh zito.Sharing
	sh.Index = ix
	if f, n := sh.Counts(); f != 0 || n != 0 {
		t.Errorf("%d, %d", f, n)
	}
}

// FEAT-0001 R22. A name a user cannot have is not answered.
func TestASearchFromANameTooLongOrWithControlCharactersGetsNoAnswer(t *testing.T) {
	sh := &zito.Sharing{Index: demoIndex(t)}
	for _, name := range []string{strings.Repeat("a", 65), "bo\x00b", "bo\nb"} {
		if _, ok := sh.Answer("acme-me", proto.IncomingSearch{Username: name, Token: 1, Query: "demo"}); ok {
			t.Errorf("answered %q", name)
		}
	}
	if _, ok := sh.Answer("acme-me", proto.IncomingSearch{Username: "bob", Token: 1, Query: "demo"}); !ok {
		t.Error("a plain name was not answered")
	}
}

// FEAT-0001 R12, R22. The same search arriving twice at once, by the server and by the parent, is answered once.
func TestTheSameSearchArrivingAtOnceByTwoWaysIsAnsweredOnce(t *testing.T) {
	sh := &zito.Sharing{Index: demoIndex(t)}
	var answered atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, ok := sh.Answer("acme-me", proto.IncomingSearch{Username: "bob", Token: 9, Query: "demo"}); ok {
				answered.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if n := answered.Load(); n != 1 {
		t.Errorf("answered %d times", n)
	}
}

// FEAT-0001 R22. A limit above what the protocol reads is held to it, so the answer can be sent.
func TestALimitAboveWhatTheProtocolReadsStillGivesAnAnswerThatCanBeSent(t *testing.T) {
	sh := &zito.Sharing{Index: demoIndex(t), Limit: 1 << 30}
	resp, ok := sh.Answer("acme-me", proto.IncomingSearch{Username: "bob", Token: 1, Query: "demo"})
	if !ok {
		t.Fatal("no answer")
	}
	if _, err := resp.Marshal(); err != nil {
		t.Fatal(err)
	}
}

// FEAT-0001 R22. A search that panics is over: the next caller for the same words searches, and is not left waiting.
func TestASearchThatPanicsDoesNotLeaveTheNextCallerWaiting(t *testing.T) {
	var s zito.Searches[string]
	func() {
		defer func() { _ = recover() }()
		s.Do(context.Background(), "same words", func(context.Context) (string, error) { panic("boom") })
	}()
	done := make(chan string, 1)
	go func() {
		v, _, err := s.Do(context.Background(), "same words", func(context.Context) (string, error) { return "ok", nil })
		if err != nil {
			v = err.Error()
		}
		done <- v
	}()
	select {
	case v := <-done:
		if v != "ok" {
			t.Errorf("%q", v)
		}
	case <-time.After(wait):
		t.Fatal("the next caller waits for a search that is gone")
	}
}

// FEAT-0001 R22. A caller who joined a search whose first caller gave up searches for itself.
func TestACallerThatJoinedASearchWhoseFirstCallerGaveUpSearchesAgain(t *testing.T) {
	var s zito.Searches[string]
	started := make(chan struct{})
	leaderCtx, cancel := context.WithCancel(context.Background())
	go s.Do(leaderCtx, "same words", func(ctx context.Context) (string, error) {
		close(started)
		<-ctx.Done()
		return "", ctx.Err()
	})
	<-started
	type result struct {
		v   string
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, _, err := s.Do(context.Background(), "same words", func(context.Context) (string, error) { return "ok", nil })
		done <- result{v, err}
	}()
	cancel()
	select {
	case r := <-done:
		if r.err != nil || r.v != "ok" {
			t.Errorf("%q %v", r.v, r.err)
		}
	case <-time.After(wait):
		t.Fatal("the joiner never got an answer")
	}
}

// FEAT-0001 R22. Two searches do not share a token: the second is refused and the first goes on.
func TestASecondSearchWithATokenInUseIsRefusedAndTheFirstGoesOn(t *testing.T) {
	s, srv, _ := open(t, nil, "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first, err := s.Search(ctx, "first one", 5)
	if err != nil {
		t.Fatal(err)
	}
	srv.nextCode(t, proto.CodeFileSearch)
	if _, err := s.Search(context.Background(), "second one", 5); err == nil {
		t.Fatal("a token in use was taken again")
	}
	select {
	case _, open := <-first:
		if !open {
			t.Error("the first search was ended by the refused one")
		}
	default:
	}
}
