package zito_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/pomentum/zito"
)

// A run on the real Soulseek network, for the owner, of the obfuscated connections that this client dials (FEAT-0001 R38). It makes one
// search, asks each user who answered for their user info, and counts the connections made to an obfuscated port and how many of them were
// answered. A peer that announces no obfuscated port is reached on its plain port as always. It runs only when the owner asks, with the
// account and ZITO_TEST_SOULSEEK_OBFUSCATED=1, and it makes no account. Of the users it logs only counts, never their names.
func TestObfuscatedConnectionsOnTheRealSoulseekNetwork(t *testing.T) {
	user, pass := os.Getenv("ZITO_TEST_SOULSEEK_USER"), os.Getenv("ZITO_TEST_SOULSEEK_PASSWORD")
	if user == "" || pass == "" || os.Getenv("ZITO_TEST_SOULSEEK_OBFUSCATED") != "1" {
		t.Skip("set ZITO_TEST_SOULSEEK_USER, ZITO_TEST_SOULSEEK_PASSWORD and ZITO_TEST_SOULSEEK_OBFUSCATED=1 to run obfuscated connections on the real network")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	s, err := zito.Open(ctx, zito.Config{Username: user, Password: pass, Listen: ":2234", ObfuscatedListen: ":2235", Obfuscated: true})
	if err != nil {
		t.Fatalf("the login: %v", err)
	}
	defer s.Close()

	sctx, scancel := context.WithTimeout(ctx, 25*time.Second)
	answers, err := s.Search(sctx, "music", uint32(time.Now().UnixNano()))
	if err != nil {
		scancel()
		t.Fatalf("the search: %v", err)
	}
	var users []string
	seen := map[string]bool{}
	for r := range answers {
		if !seen[r.Username] && len(users) < 40 {
			seen[r.Username] = true
			users = append(users, r.Username)
		}
	}
	scancel()
	t.Logf("%d users answered the search", len(users))

	var dialled, answered, plain, silent int
	for _, u := range users {
		before := s.Stats().ObfuscatedOut
		ictx, icancel := context.WithTimeout(ctx, 20*time.Second)
		_, err := s.UserInfo(ictx, u)
		icancel()
		switch obf := s.Stats().ObfuscatedOut > before; {
		case obf && err == nil:
			dialled++
			answered++
		case obf:
			dialled++
		case err == nil:
			plain++
		default:
			silent++
		}
	}
	t.Logf("of %d users: %d dialled on an obfuscated port and %d of those answered, %d answered on a plain port, %d did not answer", len(users), dialled, answered, plain, silent)
	t.Logf("connections accepted on this client's obfuscated port: %d (they need the port forwarded by hand)", s.Stats().ObfuscatedIn)
	switch {
	case dialled == 0:
		t.Skip("no user who answered announced an obfuscated port that took a connection: nothing was shown")
	case answered == 0:
		t.Errorf("%d connections were made to obfuscated ports and none was answered: the cipher or its use is wrong", dialled)
	}
}
