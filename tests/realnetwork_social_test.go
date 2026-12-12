package zito_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/pomentum/zito"
)

// A run on the real Soulseek network, for the owner, of the requests that only read (FEAT-0001 R23, R25, R26, R27): the room list, this
// account's own status and statistics, its interests, its privileges and the recommendations. It joins no room, says nothing and sends no
// message, so no other user sees it. It runs only when the owner asks, with the account and ZITO_TEST_SOULSEEK_SOCIAL=1, and it makes no
// account. The answers are logged and never the password.
func TestReadingRequestsOnTheRealSoulseekNetwork(t *testing.T) {
	user, pass := os.Getenv("ZITO_TEST_SOULSEEK_USER"), os.Getenv("ZITO_TEST_SOULSEEK_PASSWORD")
	if user == "" || pass == "" || os.Getenv("ZITO_TEST_SOULSEEK_SOCIAL") != "1" {
		t.Skip("set ZITO_TEST_SOULSEEK_USER, ZITO_TEST_SOULSEEK_PASSWORD and ZITO_TEST_SOULSEEK_SOCIAL=1 to run the reading requests on the real network")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := zito.Open(ctx, zito.Config{Username: user, Password: pass})
	if err != nil {
		t.Fatalf("the login: %v", err)
	}
	defer s.Close()

	// the ones the server answers today: a failure here is a failure
	rooms, err := s.Rooms(ctx)
	if err != nil || len(rooms.Public) == 0 {
		t.Errorf("the room list: %d rooms, %v", len(rooms.Public), err)
	} else {
		t.Logf("the room list: %d public rooms, %d private rooms", len(rooms.Public), len(rooms.Private))
	}
	st, err := s.UserStatus(ctx, user)
	if err != nil || st.Status != 2 {
		t.Errorf("this account's status: %+v, %v", st, err)
	} else {
		t.Logf("this account's status: online, privileged %v", st.Privileged)
	}
	stats, err := s.UserStats(ctx, user)
	if err != nil {
		t.Errorf("this account's statistics: %v", err)
	} else {
		t.Logf("this account's statistics: %d files in %d folders", stats.Files, stats.Folders)
	}
	left, err := s.Privileges(ctx)
	if err != nil {
		t.Errorf("the privileges: %v", err)
	} else {
		t.Logf("the privileges: %v left", left)
	}
	w, err := s.Watch(ctx, user)
	if err != nil || !w.Exists {
		t.Errorf("watching this account: %+v, %v", w, err)
	} else {
		t.Logf("watching this account: status %d", w.Status)
	}
	_ = s.Unwatch(user)

	// the ones the page calls obsolete or that the server may leave without an answer: what happens is logged, and silence is not a failure
	for name, f := range map[string]func() error{
		"interests":       func() error { _, err := s.Interests(ctx, user); return err },
		"recommendations": func() error { _, err := s.Recommendations(ctx); return err },
		"global":          func() error { _, err := s.GlobalRecommendations(ctx); return err },
		"similar users":   func() error { _, err := s.SimilarUsers(ctx); return err },
		"privileged":      func() error { _, err := s.PrivilegedUsers(ctx); return err },
	} {
		if err := f(); errors.Is(err, zito.ErrNoReply) {
			t.Logf("%s: the server gave no answer in %v", name, 20*time.Second)
		} else if err != nil {
			t.Errorf("%s: %v", name, err)
		} else {
			t.Logf("%s: answered", name)
		}
	}
}
