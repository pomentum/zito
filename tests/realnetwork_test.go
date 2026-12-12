package zito_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/share"
)

// A run on the real Soulseek network, for the owner, of what the client does when it shares (ADR-0002). It puts a few files of a
// folder this test makes, with a name nobody else has, in front of the real network, so it runs only when the owner asks for it twice: the
// account, and ZITO_TEST_SOULSEEK_SHARE=1. It makes no account, and removes its folder. The client does serve a file of the index to a peer that asks, so the three files are tiny and say they are a demo.
//
// With a second account (ZITO_TEST_SOULSEEK_USER2 and _PASSWORD2) it also searches for the demo name from that account and checks that the
// first one answers. Without one it can show that the client joined the distributed network and what reached it, not that an answer arrived.
func TestSharingOnTheRealSoulseekNetwork(t *testing.T) {
	user, pass := os.Getenv("ZITO_TEST_SOULSEEK_USER"), os.Getenv("ZITO_TEST_SOULSEEK_PASSWORD")
	if user == "" || pass == "" || os.Getenv("ZITO_TEST_SOULSEEK_SHARE") != "1" {
		t.Skip("set ZITO_TEST_SOULSEEK_USER, ZITO_TEST_SOULSEEK_PASSWORD and ZITO_TEST_SOULSEEK_SHARE=1 to share a demo folder on the real network")
	}
	secs := 90
	if v, err := strconv.Atoi(os.Getenv("ZITO_TEST_SOULSEEK_SHARE_SECONDS")); err == nil && v >= 10 && v <= 600 {
		secs = v
	}

	// a folder of three tiny files, named so that only this run can match them
	var b [4]byte
	rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	dir := t.TempDir()
	var entries []share.Entry
	for _, n := range []string{"alpha", "beta", "gamma"} {
		name := "zitodemo" + tag + " " + n + ".txt"
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("a demo file of zito's own test, safe to ignore\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, share.Entry{Folder: "zitodemo" + tag, Rel: name, Path: p, Size: 49})
	}
	ix := share.NewIndex()
	ix.Set(entries)
	sharing := &zito.Sharing{Index: ix}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(secs+60)*time.Second)
	defer cancel()
	a, err := zito.Open(ctx, zito.Config{Username: user, Password: pass, Listen: ":2234", Sharing: sharing})
	if err != nil {
		t.Fatalf("the login: %v", err)
	}
	defer a.Close()
	folders, files := sharing.Counts()
	t.Logf("logged in as the first account; told the server %d folder and %d files", folders, files)

	var got int
	if user2, pass2 := os.Getenv("ZITO_TEST_SOULSEEK_USER2"), os.Getenv("ZITO_TEST_SOULSEEK_PASSWORD2"); user2 != "" && pass2 != "" {
		b, err := zito.Open(ctx, zito.Config{Username: user2, Password: pass2, Listen: ":2235"})
		if err != nil {
			t.Fatalf("the second login: %v", err)
		}
		defer b.Close()
		// the demo files are searched for from the second account, and the first is given time to join the network and be reached
		deadline := time.Now().Add(time.Duration(secs) * time.Second)
		for time.Now().Before(deadline) && got == 0 {
			sctx, scancel := context.WithTimeout(ctx, 15*time.Second)
			ch, err := b.Search(sctx, "zitodemo"+tag, uint32(time.Now().UnixNano()))
			if err != nil {
				scancel()
				t.Fatalf("the search: %v", err)
			}
			for r := range ch {
				if r.Username == user {
					got = len(r.Files)
					scancel()
					break
				}
			}
			scancel()
		}
		t.Logf("the second account found %d of the 3 demo files from the first", got)
		if got != 3 {
			t.Errorf("the demo files were not found from the second account")
		}
	} else {
		time.Sleep(time.Duration(secs) * time.Second)
	}
	st := a.Stats()
	t.Logf("in %d seconds: a parent joined %d times (now %v), %d searches of others reached this client, %d answers sent, %d failed", secs, st.Parents, st.HasParent, st.Seen, st.Answered, st.Failed)
	if st.Parents == 0 {
		t.Errorf("the client did not join the distributed network")
	}
}
