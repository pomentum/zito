package zito_test

import (
	"context"
	"errors"
	"net"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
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
// ZITO_TEST_SOULSEEK_NOOBF=1 turns the obfuscated port off, to tell whether it changes what the server does. On Windows the first run asks
// whether to let the program through the firewall: connections from other users arrive only if the answer is yes for private networks.
// It runs only when the owner asks, with ZITO_TEST_SOULSEEK_REACH=1, and it makes no account.
// dialCount counts the connections this client makes to other users, and how many fail, so that a run with no parent can say whether the
// clients the server proposed could be reached. It logs no address.
type dialCount struct {
	ok, failed atomic.Int64
	lastErr    atomic.Value // the text of the last error, without the address
}

func (d *dialCount) dial(ctx context.Context, addr string) (net.Conn, error) {
	var nd net.Dialer
	conn, err := nd.DialContext(ctx, "tcp", addr)
	if addr != zito.DefaultServer {
		if err != nil {
			d.failed.Add(1)
			var ne *net.OpError
			if errors.As(err, &ne) {
				d.lastErr.Store(ne.Op + ": " + ne.Err.Error())
			}
		} else {
			d.ok.Add(1)
		}
	}
	return conn, err
}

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
	var dials dialCount
	s, err := zito.Open(ctx, zito.Config{Dial: dials.dial,
		Username: user, Password: pass, Listen: ":2234", ObfuscatedListen: ":2235", Obfuscated: os.Getenv("ZITO_TEST_SOULSEEK_NOOBF") != "1",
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

	// the clients the server proposes as parents are dialled in the first seconds after the login: say how that went
	time.Sleep(20 * time.Second)
	st0 := s.Stats()
	t.Logf("in the first 20 s: %d connections to other users made and %d failed (last error: %v); parent %v (joined %d times), %d searches reached this client", dials.ok.Load(), dials.failed.Load(), dials.lastErr.Load(), st0.HasParent, st0.Parents, st0.Seen)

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
	waitFor := 5 * time.Minute
	if v, err := strconv.Atoi(os.Getenv("ZITO_TEST_SOULSEEK_REACH_SECONDS")); err == nil && v > 0 {
		waitFor = time.Duration(v) * time.Second
	}
	t.Logf("waiting up to %v for children and for connections to the obfuscated port", waitFor)
	for end, next := time.Now().Add(waitFor), time.Now().Add(30*time.Second); time.Now().Before(end); time.Sleep(5 * time.Second) {
		st := s.Stats()
		if time.Now().After(next) {
			t.Logf("so far: parent %v (joined %d times), %d searches reached it, %d answers sent, %d children, %d connections to the obfuscated port", st.HasParent, st.Parents, st.Seen, st.Answered, st.Children, st.ObfuscatedIn)
			next = time.Now().Add(30 * time.Second)
		}
		if st.Children > 0 && st.ObfuscatedIn > 0 {
			break
		}
	}
	st := s.Stats()
	t.Logf("at the end: %d connections to other users made and %d failed", dials.ok.Load(), dials.failed.Load())
	t.Logf("R36 shown: the router forwarded %d port(s) for this client", n)
	if st.Children > 0 {
		t.Logf("R32 shown: %d clients took this one as their parent, and %d searches reached it", st.Children, st.Seen)
	} else {
		t.Logf("R32 not shown: no client took this one as its parent in the wait (parent %v, joined %d times, %d searches reached it)", st.HasParent, st.Parents, st.Seen)
	}
	if st.ObfuscatedIn > 0 {
		t.Logf("R35 shown: %d connections came to this client's obfuscated port", st.ObfuscatedIn)
	} else {
		t.Logf("R35 not shown: no connection came to the obfuscated port (it is forwarded only if the router was asked for it: this client maps the plain port)")
	}
}
