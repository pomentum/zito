package zito_test

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/proto"
	"github.com/pomentum/zito/share"
)

const wait = 10 * time.Second

func u32(v uint32) []byte { b := make([]byte, 4); binary.LittleEndian.PutUint32(b, v); return b }
func str(s string) []byte { return append(u32(uint32(len(s))), s...) }
func pack(parts ...[]byte) []byte {
	p := bytes.Join(parts, nil)
	return append(u32(uint32(len(p))), p...)
}

// ip is an address as the server writes it, with its bytes in reverse
func ip(a, b, c, d byte) []byte { return []byte{d, c, b, a} }

// fakeServer stands in for the Soulseek server, on this machine only. It answers the login as the server does (its greeting if the password
// is the one it accepts, a refusal if not) and keeps every message it is sent after.
type fakeServer struct {
	ln   net.Listener
	conn chan net.Conn
	got  chan []byte
}

func newServer(t *testing.T, password string) *fakeServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeServer{ln: ln, conn: make(chan net.Conn, 1), got: make(chan []byte, 256)}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		t.Cleanup(func() { c.Close() })
		first, err := proto.ReadFrame(c)
		if err != nil {
			return
		}
		s.got <- first // the login itself, for a test that looks at it
		user, rest := readStr(first[4:])
		pass, _ := readStr(rest)
		sum := md5.Sum([]byte(user + pass))
		_ = hex.EncodeToString(sum[:])
		if pass != password {
			_, _ = c.Write(pack(u32(1), []byte{0}, str("INVALIDPASS")))
		} else {
			_, _ = c.Write(pack(u32(1), []byte{1}, str("Welcome"), ip(10, 0, 0, 1), str("0123456789abcdef0123456789abcdef")))
		}
		s.conn <- c
		for {
			m, err := proto.ReadFrame(c)
			if err != nil {
				return
			}
			s.got <- m
		}
	}()
	return s
}

func readStr(b []byte) (string, []byte) {
	n := binary.LittleEndian.Uint32(b)
	return string(b[4 : 4+n]), b[4+n:]
}

func (s *fakeServer) addr() string { return s.ln.Addr().String() }

// next is the next message the server was sent, or fails.
func (s *fakeServer) next(t *testing.T) []byte {
	t.Helper()
	select {
	case m := <-s.got:
		return m
	case <-time.After(wait):
		t.Fatal("the server was sent nothing")
		return nil
	}
}

// nextCode reads messages until one has the code, and gives it.
func (s *fakeServer) nextCode(t *testing.T, code uint32) []byte {
	t.Helper()
	for {
		m := s.next(t)
		if c, _ := proto.Code(m); c == code {
			return m
		}
	}
}

// open logs a session in to a server that accepts, and gives both with the server's side of the connection.
func open(t *testing.T, sharing *zito.Sharing, listen string) (*zito.Session, *fakeServer, net.Conn) {
	t.Helper()
	srv := newServer(t, "pw")
	s, err := zito.Open(context.Background(), zito.Config{Username: "acme-me", Password: "pw", Server: srv.addr(), Listen: listen, Sharing: sharing, LoginWait: wait})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	var c net.Conn
	select {
	case c = <-srv.conn:
	case <-time.After(wait):
		t.Fatal("the server saw no login")
	}
	return s, srv, c
}

func demoIndex(t *testing.T) *share.Index {
	t.Helper()
	ix := share.NewIndex()
	ix.Set([]share.Entry{
		{Folder: "Crates", Rel: "House/Acme - Demo One.mp3", Path: `C:\private\place\one.mp3`, Size: 7000000, BitRate: 320, Length: 400},
		{Folder: "Crates", Rel: "House/Acme - Demo Two.flac", Path: `C:\private\place\two.flac`, Size: 30000000, SampleRate: 44100, BitDepth: 16},
		{Folder: "Crates", Rel: "Techno/Other - Loop.wav", Path: `C:\private\place\loop.wav`, Size: 1000},
	})
	return ix
}

func port(t *testing.T, addr string) int {
	t.Helper()
	_, p, _ := net.SplitHostPort(addr)
	n, _ := strconv.Atoi(p)
	return n
}
