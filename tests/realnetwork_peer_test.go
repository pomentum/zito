package zito_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/share"
)

// A run on the real Soulseek network of what one client does with another: browse, ask for user info, ask for a folder, and download a file
// (FEAT-0001 R29 to R31). It needs two accounts the owner gives (ZITO_TEST_SOULSEEK_USER and _PASSWORD, ZITO_TEST_SOULSEEK_USER2 and _PASSWORD2)
// and ZITO_TEST_SOULSEEK_PEER=1, and it makes no account. The first account shares one tiny file with a name nobody else has, and the second
// finds it, browses the first, and downloads the file. Both listen, so a router that cannot forward ports, or two clients behind one
// router that does not loop back, makes it fail: run the second account from another network when it does. The file is 49 bytes of text.
func TestPeersOnTheRealSoulseekNetwork(t *testing.T) {
	user, pass := os.Getenv("ZITO_TEST_SOULSEEK_USER"), os.Getenv("ZITO_TEST_SOULSEEK_PASSWORD")
	user2, pass2 := os.Getenv("ZITO_TEST_SOULSEEK_USER2"), os.Getenv("ZITO_TEST_SOULSEEK_PASSWORD2")
	if user == "" || pass == "" || user2 == "" || pass2 == "" || os.Getenv("ZITO_TEST_SOULSEEK_PEER") != "1" {
		t.Skip("set both accounts and ZITO_TEST_SOULSEEK_PEER=1 to run two clients against each other on the real network")
	}
	var rnd [4]byte
	rand.Read(rnd[:])
	tag := hex.EncodeToString(rnd[:])
	name := "zitopeer" + tag + " demo.txt"
	content := []byte("a demo file of zito's own test, safe to ignore\n")
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, content, 0o600); err != nil {
		t.Fatal(err)
	}
	ix := share.NewIndex()
	ix.Set([]share.Entry{{Folder: "zitopeer" + tag, Rel: name, Path: p, Size: uint64(len(content))}})

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	a, err := zito.Open(ctx, zito.Config{Username: user, Password: pass, Listen: ":2234", Sharing: &zito.Sharing{Index: ix, Description: "zito test, safe to ignore"}})
	if err != nil {
		t.Fatalf("the first login: %v", err)
	}
	defer a.Close()
	b, err := zito.Open(ctx, zito.Config{Username: user2, Password: pass2, Listen: ":2235"})
	if err != nil {
		t.Fatalf("the second login: %v", err)
	}
	defer b.Close()

	// find the file from the second account, giving the first time to be heard of
	var virtual string
	for end := time.Now().Add(90 * time.Second); virtual == "" && time.Now().Before(end); {
		sctx, scancel := context.WithTimeout(ctx, 15*time.Second)
		ch, err := b.Search(sctx, "zitopeer"+tag, uint32(time.Now().UnixNano()))
		if err != nil {
			scancel()
			t.Fatalf("the search: %v", err)
		}
		for r := range ch {
			if r.Username == user && len(r.Files) > 0 {
				virtual = r.Files[0].Name
				scancel()
				break
			}
		}
		scancel()
	}
	if virtual == "" {
		t.Fatal("the shared file was not found from the second account")
	}
	t.Logf("found %q", virtual)

	list, err := b.Browse(ctx, user)
	if err != nil {
		t.Fatalf("browse: %v", err)
	}
	var found bool
	for _, d := range list.Public {
		for _, f := range d.Files {
			found = found || d.Path+`\`+f.Name == virtual
		}
	}
	t.Logf("browse: %d folders, the file listed: %v", len(list.Public), found)
	if !found {
		t.Error("the file was not in the browse list")
	}
	if info, err := b.UserInfo(ctx, user); err != nil || !strings.Contains(info.Description, "zito test") {
		t.Errorf("user info: %+v %v", info, err)
	}
	folder := virtual[:strings.LastIndex(virtual, `\`)]
	if fc, err := b.Folder(ctx, user, folder); err != nil || len(fc.Folders) == 0 {
		t.Errorf("folder: %+v %v", fc, err)
	}

	var got bytes.Buffer
	n, err := b.Download(ctx, user, virtual, &got, 0)
	if err != nil || n != uint64(len(content)) || !bytes.Equal(got.Bytes(), content) {
		t.Fatalf("download: %d bytes, %v", n, err)
	}
	t.Logf("downloaded %d bytes", n)
	for end := time.After(10 * time.Second); ; {
		select {
		case e := <-a.Events():
			if u, ok := e.(zito.Uploaded); ok {
				t.Logf("the first account saw its upload end: %+v", u)
				return
			}
		case <-end:
			t.Error("the first account saw no upload end")
			return
		}
	}
}
