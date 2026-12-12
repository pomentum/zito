package zito_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/proto"
	"github.com/pomentum/zito/share"
)

// recorder keeps every event of a session, so that a test can wait for the one it expects whatever came before it.
type recorder struct {
	mu  sync.Mutex
	got []zito.Event
}

func record(s *zito.Session) *recorder {
	r := &recorder{}
	go func() {
		for e := range s.Events() {
			r.mu.Lock()
			r.got = append(r.got, e)
			r.mu.Unlock()
		}
	}()
	return r
}

// count is how many events have come.
func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.got)
}

// hasSince says whether an event that match accepts came after the first n events.
func (r *recorder) hasSince(n int, match func(zito.Event) bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return n < len(r.got) && slices.ContainsFunc(r.got[n:], match)
}

// has says whether an event that match accepts has come.
func (r *recorder) has(match func(zito.Event) bool) bool { return r.hasSince(0, match) }

// wait waits up to d for an event that match accepts, and logs what it waited for.
func (r *recorder) wait(t *testing.T, what string, d time.Duration, match func(zito.Event) bool) bool {
	t.Helper()
	return r.waitSince(t, what, d, 0, match)
}

// waitSince is wait for an event that came after the first n.
func (r *recorder) waitSince(t *testing.T, what string, d time.Duration, n int, match func(zito.Event) bool) bool {
	t.Helper()
	start := time.Now()
	for time.Since(start) < d {
		if r.hasSince(n, match) {
			t.Logf("%s (%s)", what, time.Since(start).Round(100*time.Millisecond))
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

// firstAnswer reads the answers of a search for up to d and gives the first from the user.
func firstAnswer(ch <-chan proto.SearchResponse, user string, d time.Duration) (proto.SearchResponse, bool) {
	end := time.After(d)
	for {
		select {
		case r, ok := <-ch:
			if !ok {
				return proto.SearchResponse{}, false
			}
			if r.Username == user && len(r.Files) > 0 {
				return r, true
			}
		case <-end:
			return proto.SearchResponse{}, false
		}
	}
}

// A run on the real Soulseek network, for the owner, of what two accounts say to each other (FEAT-0001 R23 to R26, R28 and R33): a
// private message each way, a room the first account makes and the second joins, says a line in and leaves, a user's interests, the status
// of the first account as the second watches it go and come back, a search of one user's files, of a room and of a wishlist, and a session
// that stays open with a ping every 5 s. The room has a name nobody else has and is empty, and so gone, when both have left. The accounts run
// in one process on one machine, so a connection from one to the other goes to this machine as in TestPeersOnTheRealSoulseekNetwork. It
// runs only when the owner asks, with ZITO_TEST_SOULSEEK_TALK=1 and two accounts, and it makes no account.
func TestTwoAccountsTalkOnTheRealSoulseekNetwork(t *testing.T) {
	user, pass := os.Getenv("ZITO_TEST_SOULSEEK_USER"), os.Getenv("ZITO_TEST_SOULSEEK_PASSWORD")
	user2, pass2 := os.Getenv("ZITO_TEST_SOULSEEK_USER2"), os.Getenv("ZITO_TEST_SOULSEEK_PASSWORD2")
	if user == "" || pass == "" || user2 == "" || pass2 == "" || os.Getenv("ZITO_TEST_SOULSEEK_TALK") != "1" {
		t.Skip("set both accounts and ZITO_TEST_SOULSEEK_TALK=1 to run two clients talking to each other on the real network")
	}
	var rnd [4]byte
	rand.Read(rnd[:])
	tag := hex.EncodeToString(rnd[:])
	room, like := "zitotalk"+tag, "zito test "+tag
	name := "zitotalk" + tag + " demo.txt"
	content := []byte("a demo file of zito's own test, safe to ignore\n")
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, content, 0o600); err != nil {
		t.Fatal(err)
	}
	ix := share.NewIndex()
	ix.Set([]share.Entry{{Folder: "zitotalk" + tag, Rel: name, Path: p, Size: uint64(len(content))}})

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	same := &sameMachine{}
	cfgA := zito.Config{Username: user, Password: pass, Listen: ":2234", Dial: same.dial, PingEvery: 5 * time.Second,
		Sharing: &zito.Sharing{Index: ix, Description: "zito test, safe to ignore"}}
	a, err := zito.Open(ctx, cfgA)
	if err != nil {
		t.Fatalf("the first login: %v", err)
	}
	defer a.Close()
	b, err := zito.Open(ctx, zito.Config{Username: user2, Password: pass2, Listen: ":2235", Dial: same.dial, PingEvery: 5 * time.Second})
	if err != nil {
		t.Fatalf("the second login: %v", err)
	}
	defer b.Close()
	ra, rb := record(a), record(b)

	// R25: the second account watches the first
	w, err := b.Watch(ctx, user)
	if err != nil || !w.Exists || w.Status != proto.StatusOnline {
		t.Fatalf("watching the first account: %+v, %v", w, err)
	}
	t.Logf("watching the first account: online")

	// R24: a private message each way
	m1, m2 := "zito test message one "+tag, "zito test message two "+tag
	if err := b.Message(user, m1); err != nil {
		t.Fatalf("message: %v", err)
	}
	if !ra.wait(t, "the first account got the private message", 30*time.Second, func(e zito.Event) bool {
		m, ok := e.(proto.PrivateMessage)
		return ok && m.Username == user2 && m.Text == m1 && m.New
	}) {
		t.Error("the first account got no private message in 30 s")
	}
	if err := a.Message(user2, m2); err != nil {
		t.Fatalf("message: %v", err)
	}
	if !rb.wait(t, "the second account got the private message", 30*time.Second, func(e zito.Event) bool {
		m, ok := e.(proto.PrivateMessage)
		return ok && m.Username == user && m.Text == m2 && m.New
	}) {
		t.Error("the second account got no private message in 30 s")
	}

	// R26: what the second account learns of the first account's likes
	if err := a.Like(like); err != nil {
		t.Fatalf("like: %v", err)
	}
	defer a.Unlike(like)
	var liked bool
	for end := time.Now().Add(20 * time.Second); !liked && time.Now().Before(end); time.Sleep(time.Second) {
		in, err := b.Interests(ctx, user)
		if err != nil {
			t.Errorf("interests of the first account: %v", err)
			break
		}
		liked = slices.Contains(in.Likes, like)
	}
	if !liked {
		t.Error("the second account did not see the like of the first")
	} else {
		t.Logf("the second account saw the like of the first")
	}

	// R23: a room that the first account makes
	st, err := a.Join(ctx, room, false)
	if err != nil {
		t.Fatalf("the first account joins the room: %v", err)
	}
	t.Logf("the first account joined %q: %d users", room, len(st.Users))
	st, err = b.Join(ctx, room, false)
	if err != nil {
		t.Fatalf("the second account joins the room: %v", err)
	}
	if !slices.ContainsFunc(st.Users, func(u proto.RoomUser) bool { return u.Username == user }) {
		t.Errorf("the room's users, as the second account joined, do not include the first: %+v", st.Users)
	}
	if !ra.wait(t, "the first account heard that the second joined", 30*time.Second, func(e zito.Event) bool {
		j, ok := e.(proto.UserJoined)
		return ok && j.Room == room && j.User.Username == user2
	}) {
		t.Error("the first account did not hear that the second joined")
	}
	r1, r2 := "zito test line one "+tag, "zito test line two "+tag
	if err := b.Say(room, r1); err != nil {
		t.Fatalf("say: %v", err)
	}
	if !ra.wait(t, "the first account heard the second in the room", 30*time.Second, func(e zito.Event) bool {
		m, ok := e.(proto.RoomMessage)
		return ok && m.Room == room && m.Username == user2 && m.Text == r1
	}) {
		t.Error("the first account did not hear the second say a line")
	}
	if err := a.Say(room, r2); err != nil {
		t.Fatalf("say: %v", err)
	}
	if !rb.wait(t, "the second account heard the first in the room", 30*time.Second, func(e zito.Event) bool {
		m, ok := e.(proto.RoomMessage)
		return ok && m.Room == room && m.Username == user && m.Text == r2
	}) {
		t.Error("the second account did not hear the first say a line")
	}

	// R28: a search of one user's files, and of a room's. The first account shares the file, so it answers each.
	query := "zitotalk" + tag
	sctx, scancel := context.WithTimeout(ctx, 40*time.Second)
	ch, err := b.SearchUser(sctx, user, query, uint32(time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("search of a user: %v", err)
	}
	if r, ok := firstAnswer(ch, user, 40*time.Second); !ok {
		t.Error("the search of the first account's files got no answer in 40 s")
	} else {
		t.Logf("the search of the first account's files: %q", r.Files[0].Name)
	}
	scancel()
	// the server may leave a search that comes right after another with no answer, so the room search is tried up to three times, and the
	// first account's counters say whether the server ever sent it the search
	before := a.Stats()
	var roomAnswered bool
	for try := 1; try <= 3 && !roomAnswered; try++ {
		sctx, scancel = context.WithTimeout(ctx, 30*time.Second)
		ch, err = b.SearchRoom(sctx, room, query, uint32(time.Now().UnixNano()))
		if err != nil {
			scancel()
			t.Fatalf("search of a room: %v", err)
		}
		if r, ok := firstAnswer(ch, user, 30*time.Second); ok {
			roomAnswered = true
			t.Logf("the search of the room, on try %d: %q", try, r.Files[0].Name)
		}
		scancel()
	}
	if !roomAnswered {
		after := a.Stats()
		t.Errorf("the search of the room got no answer from the first account in three tries. The first account saw %d more searches of others, answered %d and failed %d: if it saw none, the server did not send the room search to it",
			after.Seen-before.Seen, after.Answered-before.Answered, after.Failed-before.Failed)
	}
	// a wishlist search is asked of the network by the server once in its interval, so the wait is the server's choice: no answer is logged, and not a failure
	sctx, scancel = context.WithTimeout(ctx, 60*time.Second)
	ch, err = b.Wishlist(sctx, query, uint32(time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("wishlist search: %v", err)
	}
	if r, ok := firstAnswer(ch, user, 60*time.Second); !ok {
		t.Logf("the wishlist search got no answer in 60 s (the server's interval is %v)", b.WishlistInterval())
	} else {
		t.Logf("the wishlist search: %q", r.Files[0].Name)
	}
	scancel()

	// R23: the second account leaves, and the first hears it
	if err := b.Leave(ctx, room); err != nil {
		t.Errorf("leave: %v", err)
	}
	if !ra.wait(t, "the first account heard that the second left", 30*time.Second, func(e zito.Event) bool {
		l, ok := e.(zito.UserLeft)
		return ok && l.Room == room && l.Username == user2
	}) {
		t.Error("the first account did not hear that the second left")
	}
	if err := a.Leave(ctx, room); err != nil {
		t.Errorf("leave: %v", err)
	}

	// R33: both sessions have been open for minutes with a ping every 5 s, and the server has not ended either
	if a.Err() != nil || b.Err() != nil {
		t.Errorf("a session ended while pinging: %v, %v", a.Err(), b.Err())
	} else {
		t.Logf("both sessions are still open after pinging every 5 s")
	}

	// R25: the first account goes, and the second, who watches it, is told
	a.Close()
	if !rb.wait(t, "the second account was told that the first went offline", 60*time.Second, func(e zito.Event) bool {
		s, ok := e.(proto.UserStatus)
		return ok && s.Username == user && s.Status == proto.StatusOffline
	}) {
		t.Error("the second account was not told that the first went offline")
	}
	// R24: the first account comes back. The server sends a private message again until it is acknowledged, so the first message, which was
	// acknowledged, must not come again. A login that the server does not answer is not a failure of the library, and is logged.
	mark := rb.count()
	a2, err := zito.Open(ctx, cfgA)
	if err != nil {
		t.Logf("the first account could not log in again, so the acknowledgement and the status coming back are not shown: %v", err)
		return
	}
	defer a2.Close()
	ra2 := record(a2)
	if !rb.waitSince(t, "the second account was told that the first came back", 60*time.Second, mark, func(e zito.Event) bool {
		s, ok := e.(proto.UserStatus)
		return ok && s.Username == user && s.Status == proto.StatusOnline
	}) {
		t.Error("the second account was not told that the first came back")
	}
	time.Sleep(15 * time.Second) // a message sent again comes in the first seconds after the login: this is a wait before a check that nothing came
	if ra2.has(func(e zito.Event) bool { m, ok := e.(proto.PrivateMessage); return ok && m.Text == m1 }) {
		t.Error("the private message came again after the login, so it was not acknowledged")
	} else {
		t.Logf("the private message did not come again after the login: it was acknowledged")
	}
}
