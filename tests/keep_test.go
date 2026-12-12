package zito_test

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/proto"
)

// loginServer stands in for the server and accepts every connection. After the login it calls onLogin with the number of the login, from 1,
// and the connection, and keeps what the client sends on got.
type loginServer struct {
	ln     net.Listener
	logins atomic.Int32
	got    chan []byte
}

func newLoginServer(t *testing.T, accept bool, onLogin func(n int, c net.Conn)) *loginServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &loginServer{ln: ln, got: make(chan []byte, 256)}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if _, err := proto.ReadFrame(c); err != nil {
					return
				}
				n := int(s.logins.Add(1))
				if !accept {
					c.Write(pack(u32(1), []byte{0}, str("INVALIDPASS")))
					return
				}
				c.Write(pack(u32(1), []byte{1}, str("Welcome"), ip(10, 0, 0, 1), str("0123456789abcdef0123456789abcdef")))
				if onLogin != nil {
					onLogin(n, c)
				}
				for {
					m, err := proto.ReadFrame(c)
					if err != nil {
						return
					}
					select {
					case s.got <- m:
					default:
					}
				}
			}()
		}
	}()
	return s
}

func (s *loginServer) cfg() zito.Config {
	return zito.Config{Username: "acme-me", Password: "pw", Server: s.ln.Addr().String(), LoginWait: wait, RetryMin: 20 * time.Millisecond, RetryMax: 80 * time.Millisecond}
}

// FEAT-0001 R33.
func TestTheSessionPingsTheServerOnItsOwnAndEndsWhenThePingCannotBeSent(t *testing.T) {
	var server net.Conn
	s := newLoginServer(t, true, func(_ int, c net.Conn) { server = c })
	cfg := s.cfg()
	cfg.PingEvery = time.Second
	sess, err := zito.Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	deadline := time.After(wait)
	pings := 0
	for pings < 2 {
		select {
		case m := <-s.got:
			if c, _ := proto.Code(m); c == proto.CodeServerPing {
				pings++
			}
		case <-deadline:
			t.Fatalf("%d pings in %s", pings, wait)
		}
	}
	server.Close()
	select {
	case <-sess.Done():
	case <-time.After(wait):
		t.Fatal("the session did not end when the server went")
	}
	if sess.Err() == nil {
		t.Error("the session ended with no reason")
	}
}

// FEAT-0001 R34.
func TestKeepOpensASessionAgainAfterOneEndsAndGivesEachToTheProgram(t *testing.T) {
	s := newLoginServer(t, true, func(n int, c net.Conn) {
		if n == 1 {
			time.Sleep(200 * time.Millisecond) // the login completes, then the first session is cut
			c.Close()
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opened := make(chan *zito.Session, 4)
	done := make(chan error, 1)
	go func() { done <- zito.Keep(ctx, s.cfg(), func(sess *zito.Session) { opened <- sess }) }()
	var first, second *zito.Session
	for _, p := range []**zito.Session{&first, &second} {
		select {
		case *p = <-opened:
		case <-time.After(wait):
			t.Fatal("no session was opened")
		}
	}
	if first == second {
		t.Error("the same session was given twice")
	}
	select {
	case <-first.Done():
	case <-time.After(wait):
		t.Error("the first session did not end")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%v", err)
		}
	case <-time.After(wait):
		t.Fatal("Keep did not stop when its context ended")
	}
	select {
	case <-second.Done():
	case <-time.After(wait):
		t.Error("the last session was left open")
	}
}

// FEAT-0001 R34: a refused login and a login from somewhere else are not tried again.
func TestKeepDoesNotOpenAgainAfterARefusedLoginOrARelogin(t *testing.T) {
	refused := newLoginServer(t, false, nil)
	err := zito.Keep(context.Background(), refused.cfg(), func(*zito.Session) { t.Error("a session was opened") })
	var login zito.ErrLogin
	if !errors.As(err, &login) || login.Reason != "INVALIDPASS" {
		t.Fatalf("%v", err)
	}
	time.Sleep(300 * time.Millisecond) // a retry, if there were one, would come within this
	if n := refused.logins.Load(); n != 1 {
		t.Errorf("%d logins after a refusal", n)
	}

	relogged := newLoginServer(t, true, func(_ int, c net.Conn) { c.Write(pack(u32(proto.CodeRelogged))) })
	if err := zito.Keep(context.Background(), relogged.cfg(), func(*zito.Session) {}); !errors.Is(err, zito.ErrRelogged) {
		t.Fatalf("%v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if n := relogged.logins.Load(); n != 1 {
		t.Errorf("%d logins after a login from somewhere else", n)
	}
}

// FEAT-0001 R34: a server that cannot be reached is tried again after a wait, until the context ends.
func TestKeepTriesAgainForAServerThatCannotBeReached(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close() // nothing listens there now
	cfg := zito.Config{Username: "acme-me", Password: "pw", Server: addr, RetryMin: 10 * time.Millisecond, RetryMax: 20 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	var dials atomic.Int32
	cfg.Dial = func(ctx context.Context, a string) (net.Conn, error) {
		dials.Add(1)
		var d net.Dialer
		return d.DialContext(ctx, "tcp", a)
	}
	if err := zito.Keep(ctx, cfg, func(*zito.Session) { t.Error("a session was opened") }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%v", err)
	}
	if n := dials.Load(); n < 3 {
		t.Errorf("%d tries in 400 ms", n)
	}
}
