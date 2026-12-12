package zito_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/proto"
)

func strs(list ...string) []byte {
	out := u32(uint32(len(list)))
	for _, s := range list {
		out = append(out, str(s)...)
	}
	return out
}

func nums(list ...uint32) []byte {
	out := u32(uint32(len(list)))
	for _, n := range list {
		out = append(out, u32(n)...)
	}
	return out
}

// nextEvent is the next event of a session, or fails.
func nextEvent(t *testing.T, s *zito.Session) zito.Event {
	t.Helper()
	select {
	case e, ok := <-s.Events():
		if !ok {
			t.Fatal("the events ended")
		}
		return e
	case <-time.After(wait):
		t.Fatal("no event arrived")
		return nil
	}
}

// answerOnce reads the request the server was sent and writes the reply, from a goroutine so that the call that waits for it can run.
func answerOnce(t *testing.T, srv *fakeServer, c net.Conn, code uint32, reply []byte) <-chan []byte {
	t.Helper()
	got := make(chan []byte, 1)
	go func() {
		for {
			select {
			case m := <-srv.got:
				if cc, _ := proto.Code(m); cc == code {
					got <- m
					c.Write(reply)
					return
				}
			case <-time.After(wait):
				return
			}
		}
	}()
	return got
}

func framed(m []byte) []byte { return append(u32(uint32(len(m))), m...) }

// FEAT-0001 R23.
func TestJoiningARoomGivesItsUsersAndWhatHappensInItArrivesAsEvents(t *testing.T) {
	s, srv, c := open(t, nil, "")
	// two users, their statuses, their stats, the slots and the country codes
	body := pack(u32(proto.CodeJoinRoom), str("house"), strs("acme-a", "acme-b"), nums(2, 0),
		u32(2), u32(5000), u32(0), u32(0), u32(100), u32(7), u32(9000), u32(0), u32(0), u32(200), u32(8),
		nums(0, 0), strs("", ""))
	sent := answerOnce(t, srv, c, proto.CodeJoinRoom, body)
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	st, err := s.Join(ctx, "house", false)
	if err != nil {
		t.Fatal(err)
	}
	if want := framed(<-sent); !bytes.Equal(want, proto.JoinRoom("house", false)) {
		t.Fatalf("the join sent was %q", want)
	}
	if st.Room != "house" || len(st.Users) != 2 || st.Users[0].Username != "acme-a" || st.Users[0].Status != 2 || st.Users[0].AvgSpeed != 5000 ||
		st.Users[1].Files != 200 || st.Private {
		t.Fatalf("%+v", st)
	}

	c.Write(pack(u32(proto.CodeSayChatroom), str("house"), str("acme-a"), str("hello room")))
	if e := nextEvent(t, s); e != (proto.RoomMessage{Room: "house", Username: "acme-a", Text: "hello room"}) {
		t.Fatalf("%+v", e)
	}
	c.Write(pack(u32(proto.CodeUserJoinedRoom), str("house"), str("acme-c"), u32(2), u32(1000), u32(0), u32(0), u32(5), u32(1), u32(0), str("")))
	if e, ok := nextEvent(t, s).(proto.UserJoined); !ok || e.Room != "house" || e.User.Username != "acme-c" || e.User.Files != 5 {
		t.Fatalf("%+v", e)
	}
	c.Write(pack(u32(proto.CodeUserLeftRoom), str("house"), str("acme-c")))
	if e := nextEvent(t, s); e != (zito.UserLeft{Room: "house", Username: "acme-c"}) {
		t.Fatalf("%+v", e)
	}

	// what this client says goes out as the protocol writes it
	if err := s.Say("house", "hi all"); err != nil {
		t.Fatal(err)
	}
	if m := srv.nextCode(t, proto.CodeSayChatroom); !bytes.Equal(framed(m), proto.SayChatroom("house", "hi all")) {
		t.Fatalf("%q", m)
	}
}

// FEAT-0001 R23: a private room says its owner and its operators.
func TestAPrivateRoomSaysItsOwnerAndOperators(t *testing.T) {
	body := pack(u32(proto.CodeJoinRoom), str("crew"), strs("acme-a"), nums(2), u32(1), u32(0), u32(0), u32(0), u32(0), nums(0), strs(""), str("acme-owner"), strs("acme-op"))
	st, err := proto.ParseJoinRoom(body[4:])
	if err != nil {
		t.Fatal(err)
	}
	if !st.Private || st.Owner != "acme-owner" || len(st.Operators) != 1 || st.Operators[0] != "acme-op" {
		t.Fatalf("%+v", st)
	}
}

// FEAT-0001 R23: the list of rooms, and a ticker.
func TestTheRoomListAndTheTickersOfARoom(t *testing.T) {
	s, srv, c := open(t, nil, "")
	body := pack(u32(proto.CodeRoomList), strs("house", "techno"), nums(40, 12), strs("mine"), nums(1), strs("theirs"), nums(3), strs("ops"))
	answerOnce(t, srv, c, proto.CodeRoomList, body)
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	l, err := s.Rooms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Public) != 2 || l.Public[1] != (proto.RoomCount{Name: "techno", Users: 12}) || l.Owned[0].Name != "mine" || l.Private[0].Users != 3 || l.Operated[0] != "ops" {
		t.Fatalf("%+v", l)
	}
	c.Write(pack(u32(proto.CodeRoomTickerAdded), str("house"), str("acme-a"), str("on air")))
	if e := nextEvent(t, s); e != (zito.TickerAdded{Room: "house", Username: "acme-a", Text: "on air"}) {
		t.Fatalf("%+v", e)
	}
	c.Write(pack(u32(proto.CodeRoomTickerRemoved), str("house"), str("acme-a")))
	if e := nextEvent(t, s); e != (zito.TickerRemoved{Room: "house", Username: "acme-a"}) {
		t.Fatalf("%+v", e)
	}
}

// FEAT-0001 R24.
func TestAPrivateMessageArrivesAsAnEventAndIsAcknowledgedAndOneIsSentAsWritten(t *testing.T) {
	s, srv, c := open(t, nil, "")
	c.Write(pack(u32(proto.CodeMessageUser), u32(41), u32(1700000000), str("acme-a"), str("are you there"), []byte{1}))
	e, ok := nextEvent(t, s).(proto.PrivateMessage)
	if !ok || e.ID != 41 || e.Username != "acme-a" || e.Text != "are you there" || !e.New {
		t.Fatalf("%+v", e)
	}
	if m := srv.nextCode(t, proto.CodeMessageAcked); !bytes.Equal(framed(m), proto.MessageAcked(41)) {
		t.Fatalf("the acknowledgement was %q", m)
	}
	if err := s.Message("acme-a", "yes"); err != nil {
		t.Fatal(err)
	}
	if m := srv.nextCode(t, proto.CodeMessageUser); !bytes.Equal(framed(m), proto.MessageUser("acme-a", "yes")) {
		t.Fatalf("%q", m)
	}
	for _, bad := range []struct{ user, text string }{{"", "x"}, {"acme-a", ""}, {"a\x00b", "x"}} {
		if err := s.Message(bad.user, bad.text); err == nil {
			t.Errorf("%q, %q was sent", bad.user, bad.text)
		}
	}
}

// FEAT-0001 R25.
func TestWatchingAUserGivesTheirStateAndTheirChangesArriveAsEvents(t *testing.T) {
	s, srv, c := open(t, nil, "")
	answerOnce(t, srv, c, proto.CodeWatchUser, pack(u32(proto.CodeWatchUser), str("acme-a"), []byte{1}, u32(2), u32(7000), u32(0), u32(0), u32(300), u32(20), str("DE")))
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	w, err := s.Watch(ctx, "acme-a")
	if err != nil {
		t.Fatal(err)
	}
	if !w.Exists || w.Status != 2 || w.AvgSpeed != 7000 || w.Files != 300 || w.Folders != 20 {
		t.Fatalf("%+v", w)
	}
	c.Write(pack(u32(proto.CodeGetUserStatus), str("acme-a"), u32(0), []byte{0}))
	if e := nextEvent(t, s); e != (proto.UserStatus{Username: "acme-a", Status: 0}) {
		t.Fatalf("%+v", e)
	}
	// a user who does not exist
	answerOnce(t, srv, c, proto.CodeWatchUser, pack(u32(proto.CodeWatchUser), str("acme-none"), []byte{0}))
	w, err = s.Watch(ctx, "acme-none")
	if err != nil || w.Exists {
		t.Fatalf("%+v %v", w, err)
	}
}

// FEAT-0001 R25: an answer to a request is not also an event.
func TestTheAnswerToAStatusRequestIsNotAlsoAnEvent(t *testing.T) {
	s, srv, c := open(t, nil, "")
	answerOnce(t, srv, c, proto.CodeGetUserStatus, pack(u32(proto.CodeGetUserStatus), str("acme-a"), u32(2), []byte{1}))
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	st, err := s.UserStatus(ctx, "acme-a")
	if err != nil || st.Status != 2 || !st.Privileged {
		t.Fatalf("%+v %v", st, err)
	}
	answerOnce(t, srv, c, proto.CodeGetUserStats, pack(u32(proto.CodeGetUserStats), str("acme-a"), u32(9000), u32(0), u32(0), u32(10), u32(2)))
	stats, err := s.UserStats(ctx, "acme-a")
	if err != nil || stats.AvgSpeed != 9000 || stats.Files != 10 || stats.Folders != 2 {
		t.Fatalf("%+v %v", stats, err)
	}
	select {
	case e := <-s.Events():
		t.Fatalf("an event came with the answers: %+v", e)
	case <-time.After(300 * time.Millisecond):
	}
}

// FEAT-0001 R26.
func TestInterestsAndRecommendationsAreAskedAndAnswered(t *testing.T) {
	s, srv, c := open(t, nil, "")
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()

	answerOnce(t, srv, c, proto.CodeUserInterests, pack(u32(proto.CodeUserInterests), str("acme-a"), strs("house", "dub"), strs("polka")))
	in, err := s.Interests(ctx, "acme-a")
	if err != nil || len(in.Likes) != 2 || in.Likes[1] != "dub" || in.Hates[0] != "polka" {
		t.Fatalf("%+v %v", in, err)
	}

	rec := pack(u32(proto.CodeRecommendations), u32(2), str("garage"), u32(5), str("uk garage"), u32(3), u32(1), str("polka"), u32(0xFFFFFFFE)) // -2
	answerOnce(t, srv, c, proto.CodeRecommendations, rec)
	r, err := s.Recommendations(ctx)
	if err != nil || len(r.Recommended) != 2 || r.Recommended[0] != (proto.Scored{Item: "garage", Score: 5}) || r.Unwanted[0] != (proto.Scored{Item: "polka", Score: -2}) {
		t.Fatalf("%+v %v", r, err)
	}

	answerOnce(t, srv, c, proto.CodeGlobalRecommendations, pack(u32(proto.CodeGlobalRecommendations), u32(1), str("ambient"), u32(9), u32(0)))
	g, err := s.GlobalRecommendations(ctx)
	if err != nil || len(g.Recommended) != 1 || g.Recommended[0].Item != "ambient" {
		t.Fatalf("%+v %v", g, err)
	}

	answerOnce(t, srv, c, proto.CodeSimilarUsers, pack(u32(proto.CodeSimilarUsers), u32(1), str("acme-b"), u32(4)))
	u, err := s.SimilarUsers(ctx)
	if err != nil || len(u) != 1 || u[0] != (proto.RatedUser{Username: "acme-b", Rating: 4}) {
		t.Fatalf("%+v %v", u, err)
	}

	answerOnce(t, srv, c, proto.CodeItemRecommendations, pack(u32(proto.CodeItemRecommendations), str("house"), u32(1), str("deep house"), u32(7)))
	ir, err := s.ItemRecommendations(ctx, "house")
	if err != nil || ir.Item != "house" || ir.Recommended[0].Score != 7 {
		t.Fatalf("%+v %v", ir, err)
	}

	answerOnce(t, srv, c, proto.CodeItemSimilarUsers, pack(u32(proto.CodeItemSimilarUsers), str("house"), strs("acme-a", "acme-b")))
	iu, err := s.ItemSimilarUsers(ctx, "house")
	if err != nil || len(iu.Users) != 2 {
		t.Fatalf("%+v %v", iu, err)
	}

	if err := s.Like("house"); err != nil {
		t.Fatal(err)
	}
	if m := srv.nextCode(t, proto.CodeAddThingILike); !bytes.Equal(framed(m), proto.AddThingILike("house")) {
		t.Fatalf("%q", m)
	}
}

// FEAT-0001 R27 and R39.
func TestPrivilegesAreCheckedListedAndGiven(t *testing.T) {
	s, srv, c := open(t, nil, "")
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	answerOnce(t, srv, c, proto.CodeCheckPrivileges, pack(u32(proto.CodeCheckPrivileges), u32(3600)))
	left, err := s.Privileges(ctx)
	if err != nil || left != time.Hour {
		t.Fatalf("%v %v", left, err)
	}
	answerOnce(t, srv, c, proto.CodePrivilegedUsers, pack(u32(proto.CodePrivilegedUsers), strs("acme-a", "acme-b")))
	users, err := s.PrivilegedUsers(ctx)
	if err != nil || len(users) != 2 {
		t.Fatalf("%v %v", users, err)
	}
	if err := s.GivePrivileges("acme-a", 0); err == nil {
		t.Error("a gift of no days was sent")
	}
	if err := s.GivePrivileges("acme-a", 3); err != nil {
		t.Fatal(err)
	}
	if m := srv.nextCode(t, proto.CodeGivePrivileges); !bytes.Equal(framed(m), proto.GivePrivileges("acme-a", 3)) {
		t.Fatalf("%q", m)
	}
}

// FEAT-0001 R28 and R40.
func TestASearchOfOneUserOfARoomAndOfAWishlistIsSentOnceWordedPlainly(t *testing.T) {
	s, srv, c := open(t, nil, "127.0.0.1:0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := s.SearchUser(ctx, "acme-a", "Acme - Demo (Mix)", 11); err != nil {
		t.Fatal(err)
	}
	if m := srv.nextCode(t, proto.CodeUserSearch); !bytes.Equal(framed(m), proto.UserSearch("acme-a", 11, "acme demo mix")) {
		t.Fatalf("%q", m)
	}
	if _, err := s.SearchRoom(ctx, "house", "demo", 12); err != nil {
		t.Fatal(err)
	}
	if m := srv.nextCode(t, proto.CodeRoomSearch); !bytes.Equal(framed(m), proto.RoomSearch("house", 12, "demo")) {
		t.Fatalf("%q", m)
	}
	ch, err := s.Wishlist(ctx, "Demo Two", 13)
	if err != nil {
		t.Fatal(err)
	}
	if m := srv.nextCode(t, proto.CodeWishlistSearch); !bytes.Equal(framed(m), proto.WishlistSearch(13, "demo two")) {
		t.Fatalf("%q", m)
	}
	// the answers of these searches arrive as the answers of a search of the network do
	conn, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.Write(proto.PeerInit("acme-a", "P"))
	conn.Write(answerFrom("acme-a", 13, `Crates\Demo Two.flac`))
	select {
	case r := <-ch:
		if r.Username != "acme-a" || r.Files[0].Name != `Crates\Demo Two.flac` {
			t.Fatalf("%+v", r)
		}
	case <-time.After(wait):
		t.Fatal("no answer arrived")
	}
	// the server says how often a wishlist may be sent
	c.Write(pack(u32(proto.CodeWishlistInterval), u32(720)))
	if e := nextEvent(t, s); e != (zito.WishlistInterval{Every: 12 * time.Minute}) || s.WishlistInterval() != 12*time.Minute {
		t.Fatalf("%+v %v", e, s.WishlistInterval())
	}
	// a token in use, and a search with no word
	if _, err := s.SearchUser(ctx, "acme-a", "again", 13); err == nil {
		t.Error("a token in use was taken")
	}
	if _, err := s.SearchRoom(ctx, "house", "()", 14); err == nil {
		t.Error("a search with no word was sent")
	}
}

// FEAT-0001 R37.
func TestAProgramThatDoesNotReadTheEventsLosesTheOldestAndTheSessionGoesOn(t *testing.T) {
	s, srv, c := open(t, nil, "")
	const total, buffer = 600, 256
	for i := 0; i < total; i++ {
		c.Write(pack(u32(proto.CodeSayChatroom), str("house"), str("acme-a"), str(fmt.Sprintf("line %d", i))))
	}
	// the session still answers a request while the events are full, and it reads the lines before the request
	answerOnce(t, srv, c, proto.CodeGetUserStatus, pack(u32(proto.CodeGetUserStatus), str("acme-a"), u32(2), []byte{0}))
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	if _, err := s.UserStatus(ctx, "acme-a"); err != nil {
		t.Fatalf("a request was not answered with the events full: %v", err)
	}
	if got := s.Stats().EventsDropped; got != total-buffer {
		t.Fatalf("%d events were counted as dropped, want %d", got, total-buffer)
	}
	// what is left is the newest, in order: the oldest were the ones dropped
	for i := total - buffer; i < total; i++ {
		select {
		case e := <-s.Events():
			m, ok := e.(proto.RoomMessage)
			if !ok || m.Text != fmt.Sprintf("line %d", i) {
				t.Fatalf("event %d is %+v, want line %d", i, e, i)
			}
		default:
			t.Fatalf("the events ended before line %d", i)
		}
	}
	if len(s.Events()) != 0 {
		t.Fatalf("%d events were left after the newest %d", len(s.Events()), buffer)
	}
}

// FEAT-0001 R37: the events end with the session.
func TestTheEventsEndWhenTheSessionEnds(t *testing.T) {
	s, _, c := open(t, nil, "")
	c.Close()
	select {
	case _, ok := <-s.Events():
		if ok {
			t.Fatal("an event came")
		}
	case <-time.After(wait):
		t.Fatal("the events did not end")
	}
	if _, err := s.UserStatus(context.Background(), "acme-a"); err == nil {
		t.Error("a request was made on an ended session")
	}
	if s.Err() == nil {
		t.Error("the session says no reason")
	}
}

// FEAT-0001 R2: a list that says more entries than there are bytes holds nothing and is refused.
func TestAListWithMoreEntriesThanBytesIsRefusedAndOneThatIsTooLargeIsRefusedFirst(t *testing.T) {
	short := pack(u32(proto.CodeRoomList), u32(90000))[4:] // 90000 names and none after
	if _, err := proto.ParseRoomList(short); !errors.Is(err, proto.ErrShort) {
		t.Errorf("a short list: %v", err)
	}
	huge := pack(u32(proto.CodeRoomList), u32(0xFFFFFFFF))[4:]
	if _, err := proto.ParseRoomList(huge); !errors.Is(err, proto.ErrLarge) {
		t.Errorf("a huge list: %v", err)
	}
	if _, err := proto.ParseJoinRoom(pack(u32(proto.CodeJoinRoom), str("x"), u32(0xFFFFFFFF))[4:]); !errors.Is(err, proto.ErrLarge) {
		t.Errorf("a huge room: %v", err)
	}
	if _, err := proto.ParsePrivateMessage(pack(u32(proto.CodeMessageUser), u32(1))[4:]); !errors.Is(err, proto.ErrShort) {
		t.Errorf("a cut message: %v", err)
	}
	if _, err := proto.ParseUserStatus(pack(u32(proto.CodeSayChatroom))[4:]); err == nil {
		t.Error("a message of another code was read")
	}
}

// FEAT-0001 R27: the server sends the list of privileged users by itself and does not answer a request for it, as the real server does: the
// list it sent is given, and no request is made.
func TestThePrivilegedUsersTheServerSentAtLoginAreGivenWithNoRequest(t *testing.T) {
	s, srv, c := open(t, nil, "")
	c.Write(pack(u32(proto.CodePrivilegedUsers), strs("acme-a", "acme-b")))
	deadline := time.After(wait)
	for got := false; !got; {
		select {
		case e := <-s.Events():
			_, got = e.(zito.PrivilegedUsers)
		case <-deadline:
			t.Fatal("the pushed list was not delivered as an event")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	users, err := s.PrivilegedUsers(ctx)
	if err != nil || len(users) != 2 || users[0] != "acme-a" {
		t.Fatalf("%v %v", users, err)
	}
	for {
		select {
		case m := <-srv.got:
			if code, _ := proto.Code(m); code == proto.CodePrivilegedUsers {
				t.Fatal("a request for the list was sent")
			}
		default:
			return
		}
	}
}
