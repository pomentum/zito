package zito_test

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/share"
)

// A run on the real Soulseek network, for the owner, of what needs the router (FEAT-0001 R32, R35 and R36) with one account: it asks the
// router to forward the listen port (UPnP, and NAT-PMP when ZITO_TEST_SOULSEEK_GATEWAY names the router), shares one file, searches once so
// that other users connect to it, and waits up to 5 minutes for a client of the network to take it as its parent and for a connection to come
// to its obfuscated port. The router's answer is the one thing the test asserts: a router that forwards nothing fails it, and the log says
// what each router said. Whether anyone takes the client as a parent, and whether a connection comes to the obfuscated port, depends on
// other people and on the port being open from outside, so the test logs that and does not fail on it; the owner reads the last lines.
// It runs only when the owner asks, with ZITO_TEST_SOULSEEK_REACH=1, and it makes no account.
func TestReachabilityOnTheRealSoulseekNetwork(t *testing.T) {
	user, pass := os.Getenv("ZITO_TEST_SOULSEEK_USER"), os.Getenv("ZITO_TEST_SOULSEEK_PASSWORD")
	if user == "" || pass == "" || os.Getenv("ZITO_TEST_SOULSEEK_REACH") != "1" {
		t.Skip("set ZITO_TEST_SOULSEEK_USER, ZITO_TEST_SOULSEEK_PASSWORD and ZITO_TEST_SOULSEEK_REACH=1 to run the router, children and obfuscated connections on the real network")
	}
	name := "zitoreach demo.txt"
	content := []byte("a demo file of zito's own test, safe to ignore\n")
	p := t.TempDir() + string(os.PathSeparator) + name
	if err := os.WriteFile(p, content, 0o600); err != nil {
		t.Fatal(err)
	}
	ix := share.NewIndex()
	ix.Set([]share.Entry{{Folder: "zitoreach", Rel: name, Path: p, Size: uint64(len(content))}})

	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
	defer cancel()
	s, err := zito.Open(ctx, zito.Config{
		Username: user, Password: pass, Listen: ":2234", ObfuscatedListen: ":2235", Obfuscated: true,
		MapPort: &zito.PortMap{UPnP: true, Gateway: os.Getenv("ZITO_TEST_SOULSEEK_GATEWAY"), Lease: 10 * time.Minute, Name: "zito test"},
		Sharing: &zito.Sharing{Index: ix, Description: "zito test, safe to ignore"},
	})
	if err != nil {
		t.Fatalf("the login: %v", err)
	}
	defer s.Close()

	var mu sync.Mutex
	var mapped []zito.PortMapped
	var failed []error
	go func() {
		for e := range s.Events() {
			switch v := e.(type) {
			case zito.PortMapped:
				mu.Lock()
				mapped = append(mapped, v)
				mu.Unlock()
				t.Logf("the router forwards port %d (%s, external address %s, lease %v)", v.ExternalPort, v.Protocol, v.ExternalIP, v.Lease)
			case zito.PortMapFailed:
				mu.Lock()
				failed = append(failed, v.Err)
				mu.Unlock()
				t.Logf("the port was not mapped: %v", v.Err)
			}
		}
	}()

	// R36: the router answers, or it does not
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(time.Second) {
		mu.Lock()
		n := len(mapped)
		mu.Unlock()
		if n > 0 {
			break
		}
	}
	mu.Lock()
	n, nf := len(mapped), len(failed)
	mu.Unlock()
	if n == 0 {
		t.Fatalf("no router forwarded the listen port in 30 s (%d refusals): R36 is not shown on this network", nf)
	}

	// a search makes users connect to this client: those whose own port is closed to it are asked by the server to connect to this one
	sctx, scancel := context.WithTimeout(ctx, 25*time.Second)
	if answers, err := s.Search(sctx, "music", uint32(time.Now().UnixNano())); err == nil {
		var users []string
		seen := map[string]bool{}
		for r := range answers {
			if !seen[r.Username] && len(users) < 40 {
				seen[r.Username] = true
				users = append(users, r.Username)
			}
		}
		scancel()
		for _, u := range users {
			ictx, icancel := context.WithTimeout(ctx, 20*time.Second)
			_, _ = s.UserInfo(ictx, u)
			icancel()
		}
	} else {
		scancel()
	}

	// R32 and R35: wait for a client to take this one as its parent, and for a connection to the obfuscated port
	t.Logf("waiting up to 5 minutes for children and for connections to the obfuscated port")
	for end := time.Now().Add(5 * time.Minute); time.Now().Before(end); time.Sleep(5 * time.Second) {
		st := s.Stats()
		if st.Children > 0 && st.ObfuscatedIn > 0 {
			break
		}
	}
	st := s.Stats()
	t.Logf("R36 shown: the router forwarded %d port(s) for this client", n)
	if st.Children > 0 {
		t.Logf("R32 shown: %d clients took this one as their parent, and %d searches reached it", st.Children, st.Seen)
	} else {
		t.Logf("R32 not shown: no client took this one as its parent in the wait (parent %v, %d searches reached it)", st.HasParent, st.Seen)
	}
	if st.ObfuscatedIn > 0 {
		t.Logf("R35 shown: %d connections came to this client's obfuscated port", st.ObfuscatedIn)
	} else {
		t.Logf("R35 not shown: no connection came to the obfuscated port (it is forwarded only if the router was asked for it: this client maps the plain port)")
	}
}
