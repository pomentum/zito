package zito_test

import (
	"context"
	"errors"
	"net"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/pomentum/zito"
)

// serverConns keeps the connections to the Soulseek server that a session opens, so that a test can cut one as a network that fails would.
type serverConns struct {
	mu    sync.Mutex
	conns []net.Conn
}

func (c *serverConns) dial(ctx context.Context, addr string) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err == nil && addr == zito.DefaultServer {
		c.mu.Lock()
		c.conns = append(c.conns, conn)
		c.mu.Unlock()
	}
	return conn, err
}

func (c *serverConns) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.conns)
}

func (c *serverConns) cutLast() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n := len(c.conns); n > 0 {
		c.conns[n-1].Close()
	}
}

// A run on the real Soulseek network, for the owner, of Keep (FEAT-0001 R34) and of the ping (R33) with one account: the session pings every
// 2 s for 20 s and stays open, then the connection to the server is cut as a network that fails would cut it, and Keep logs in again after
// the wait it was given. The account logs in twice, so the server's wait between two logins of one address can show: the test says so when
// that is what happened. Then the account logs in a second time while Keep holds a session, which puts that session out: the server says the
// account logged in somewhere else, and Keep must stop and not log in again (R34). It runs only when the owner asks, with ZITO_TEST_SOULSEEK_KEEP=1, and it makes no account.
func TestKeepOnTheRealSoulseekNetwork(t *testing.T) {
	user, pass := os.Getenv("ZITO_TEST_SOULSEEK_USER"), os.Getenv("ZITO_TEST_SOULSEEK_PASSWORD")
	if user == "" || pass == "" || os.Getenv("ZITO_TEST_SOULSEEK_KEEP") != "1" {
		t.Skip("set ZITO_TEST_SOULSEEK_USER, ZITO_TEST_SOULSEEK_PASSWORD and ZITO_TEST_SOULSEEK_KEEP=1 to run Keep on the real network")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	var conns serverConns
	opened := make(chan *zito.Session, 4)
	done := make(chan error, 1)
	go func() {
		done <- zito.Keep(ctx, zito.Config{Username: user, Password: pass, Dial: conns.dial, PingEvery: 2 * time.Second,
			RetryMin: 5 * time.Second, RetryMax: 10 * time.Second, LoginWait: 40 * time.Second}, func(s *zito.Session) { opened <- s })
	}()
	var first *zito.Session
	select {
	case first = <-opened:
	case <-time.After(60 * time.Second):
		t.Fatal("no first session in 60 s")
	}
	t.Logf("the first session is open")
	time.Sleep(20 * time.Second) // ten pings: a wait before a check that nothing ended
	if first.Err() != nil {
		t.Fatalf("the session ended while it pinged every 2 s: %v", first.Err())
	}
	t.Logf("the session is still open after ten pings")

	conns.cutLast()
	select {
	case <-first.Done():
		t.Logf("the first session ended: %v", first.Err())
	case <-time.After(30 * time.Second):
		t.Fatal("the session did not end when its connection was cut")
	}
	cut := time.Now()
	select {
	case s := <-opened:
		t.Logf("Keep opened a second session %v after the cut (the wait was 5 s)", time.Since(cut).Round(time.Second))
		if _, err := s.UserStatus(ctx, user); err != nil {
			t.Errorf("the second session does not answer: %v", err)
		}
	case <-time.After(90 * time.Second):
		t.Fatalf("Keep did not open a second session in 90 s (%d connections to the server were made)", conns.count())
	}
	cancel()
	if err := <-done; err == nil {
		t.Error("Keep returned no error after its context ended")
	}

	// R34: a login of the same account somewhere else puts Keep's session out, and Keep does not log in again
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel2()
	var conns2 serverConns
	opened2 := make(chan *zito.Session, 4)
	done2 := make(chan error, 1)
	cfg := zito.Config{Username: user, Password: pass, Dial: conns2.dial, RetryMin: 5 * time.Second, RetryMax: 10 * time.Second, LoginWait: 40 * time.Second}
	go func() { done2 <- zito.Keep(ctx2, cfg, func(s *zito.Session) { opened2 <- s }) }()
	select {
	case <-opened2:
	case <-time.After(90 * time.Second):
		t.Fatal("no session of the second Keep in 90 s")
	}
	t.Logf("a session of Keep is open, and the same account logs in a second time")
	other, err := zito.Open(ctx2, zito.Config{Username: user, Password: pass, LoginWait: 40 * time.Second})
	if err != nil {
		t.Fatalf("the second login of the account: %v", err)
	}
	defer other.Close()
	select {
	case err := <-done2:
		if !errors.Is(err, zito.ErrRelogged) {
			t.Errorf("Keep stopped with %v, and not with ErrRelogged", err)
		} else {
			t.Logf("Keep stopped with ErrRelogged: %v", err)
		}
	case <-time.After(90 * time.Second):
		t.Fatalf("Keep did not stop in 90 s after the account logged in elsewhere (%d connections were made)", conns2.count())
	}
	n := conns2.count()
	time.Sleep(15 * time.Second) // a wait before a check that nothing happened: Keep would have logged in again after its 5 s wait
	if conns2.count() != n {
		t.Errorf("Keep logged in again after ErrRelogged: %d connections, then %d", n, conns2.count())
	}
}
