package zito_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/share"
)

// A run on the real Soulseek network, for the owner, of the wishlist search (FEAT-0001 R40) with two accounts: the first shares one file by a
// name nobody else has, and the second sends a wishlist search for it. The server asks the network for a wishlist search only once in its
// interval (12 minutes when it was written), so the run waits that long and 3 minutes more, and says when the first answer came. It does not
// wait for the first account to join the distributed network, which the real server rarely lets it (BUG-0005): the account's statistics at the
// end say whether it had a parent, so that a run with no answer can be read. The accounts run in one process on one machine, as in
// TestPeersOnTheRealSoulseekNetwork. It runs only when the owner asks, with
// ZITO_TEST_SOULSEEK_WISHLIST=1 and two accounts, it lasts about 15 minutes, and it makes no account.
func TestWishlistOnTheRealSoulseekNetwork(t *testing.T) {
	user, pass := os.Getenv("ZITO_TEST_SOULSEEK_USER"), os.Getenv("ZITO_TEST_SOULSEEK_PASSWORD")
	user2, pass2 := os.Getenv("ZITO_TEST_SOULSEEK_USER2"), os.Getenv("ZITO_TEST_SOULSEEK_PASSWORD2")
	if user == "" || pass == "" || user2 == "" || pass2 == "" || os.Getenv("ZITO_TEST_SOULSEEK_WISHLIST") != "1" {
		t.Skip("set both accounts and ZITO_TEST_SOULSEEK_WISHLIST=1 to run a wishlist search on the real network (about 15 minutes)")
	}
	var rnd [4]byte
	rand.Read(rnd[:])
	tag := hex.EncodeToString(rnd[:])
	name := "zitowish" + tag + " demo.txt"
	content := []byte("a demo file of zito's own test, safe to ignore\n")
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, content, 0o600); err != nil {
		t.Fatal(err)
	}
	ix := share.NewIndex()
	ix.Set([]share.Entry{{Folder: "zitowish" + tag, Rel: name, Path: p, Size: uint64(len(content))}})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	same := &sameMachine{}
	a, err := zito.Open(ctx, zito.Config{Username: user, Password: pass, Listen: ":2234", Dial: same.dial, Sharing: &zito.Sharing{Index: ix, Description: "zito test, safe to ignore"}})
	if err != nil {
		t.Fatalf("the first login: %v", err)
	}
	defer a.Close()
	b, err := zito.Open(ctx, zito.Config{Username: user2, Password: pass2, Listen: ":2235", Dial: same.dial})
	if err != nil {
		t.Fatalf("the second login: %v", err)
	}
	defer b.Close()
	go func() {
		for range a.Events() {
		}
	}()
	go func() {
		for range b.Events() {
		}
	}()

	interval := b.WishlistInterval()
	if interval <= 0 {
		interval = 15 * time.Minute
	}
	wait := interval + 3*time.Minute
	t.Logf("the run does not wait for the first account to get a parent (BUG-0005). The server's wishlist interval is %v, so it waits up to %v", interval, wait)

	sctx, scancel := context.WithTimeout(ctx, wait)
	defer scancel()
	start := time.Now()
	ch, err := b.Wishlist(sctx, "zitowish"+tag, uint32(time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("the wishlist search: %v", err)
	}
	r, ok := firstAnswer(ch, user, wait)
	if !ok {
		t.Fatalf("the wishlist search got no answer from the first account in %v (the interval is %v). The first account, which says whether it was in the distributed network: %+v", wait, interval, a.Stats())
	}
	t.Logf("the wishlist search was answered after %v: %q. The first account: %+v", time.Since(start).Round(time.Second), r.Files[0].Name, a.Stats())
}
