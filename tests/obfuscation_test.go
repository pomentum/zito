package zito_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/proto"
)

// obfOf obfuscates one message, written from the steps of the description of the rotated key and sharing no code with the library: the key
// first, then each block of 4 bytes XORed with the key rotated 31 bits right once more than the block before it.
func obfOf(key [4]byte, msg []byte) []byte {
	k := binary.LittleEndian.Uint32(key[:])
	out := append([]byte{}, key[:]...)
	for i := 0; i < len(msg); i += 4 {
		k = k<<1 | k>>31
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], k)
		for j := 0; j < 4 && i+j < len(msg); j++ {
			out = append(out, msg[i+j]^b[j])
		}
	}
	return out
}

// writeObf sends messages the way an obfuscating peer does, a key of its own for each.
func writeObf(t *testing.T, c net.Conn, msgs ...[]byte) {
	t.Helper()
	for i, m := range msgs {
		key := [4]byte{byte(0x11 * (i + 1)), 0x5a, byte(i), 0xc3}
		if _, err := c.Write(obfOf(key, m)); err != nil {
			t.Fatal(err)
		}
	}
}

// readObf reads one obfuscated message and gives it without its length.
func readObf(t *testing.T, c net.Conn) []byte {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(wait))
	var head [8]byte
	if _, err := io.ReadFull(c, head[:]); err != nil {
		t.Fatal(err)
	}
	var key [4]byte
	copy(key[:], head[:4])
	length := obfOf(key, make([]byte, 4)) // the keystream of the first block, as the bytes that XOR with zeros
	n := binary.LittleEndian.Uint32(head[4:]) ^ binary.LittleEndian.Uint32(length[4:])
	if n > 1<<20 {
		t.Fatalf("an obfuscated message of %d bytes", n)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(c, body); err != nil {
		t.Fatal(err)
	}
	wire := append(append([]byte{}, head[4:]...), body...)
	plain := make([]byte, len(wire))
	stream := obfOf(key, make([]byte, len(wire)))[4:]
	for i := range wire {
		plain[i] = wire[i] ^ stream[i]
	}
	return plain[4:]
}

// openWith logs a session with a config in to a fake server.
func openWith(t *testing.T, cfg zito.Config) (*zito.Session, *fakeServer, net.Conn) {
	t.Helper()
	srv := newServer(t, "pw")
	cfg.Username, cfg.Password, cfg.Server, cfg.LoginWait = "acme-me", "pw", srv.addr(), wait
	s, err := zito.Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	select {
	case c := <-srv.conn:
		return s, srv, c
	case <-time.After(wait):
		t.Fatal("the server saw no login")
		return nil, nil, nil
	}
}

// serveObfAddress answers the server's question where a user is, with a plain port and an obfuscated one, whose width on the wire is given.
func serveObfAddress(srv *fakeServer, c net.Conn, user string, port, obfPort, obfWidth int) {
	go func() {
		for m := range srv.got {
			if code, _ := proto.Code(m); code != proto.CodeGetPeerAddress {
				continue
			}
			var tail []byte
			switch obfWidth {
			case 2:
				tail = []byte{byte(obfPort), byte(obfPort >> 8)}
			case 4:
				tail = u32(uint32(obfPort))
			}
			c.Write(pack(u32(proto.CodeGetPeerAddress), str(user), ip(127, 0, 0, 1), u32(uint32(port)), u32(1), tail))
		}
	}()
}

// FEAT-0001 R35: the worked example of a description of the rotated key.
func TestTheWorkedExampleOfTheRotatedKeyIsReadAndWrittenBack(t *testing.T) {
	wire, _ := hex.DecodeString("1494ee4a2028dd952850ba2b4aa37457")
	plain, _ := hex.DecodeString("08000000790000" + "00e8030000")
	got, err := proto.Deobfuscate(wire)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("%x %v", got, err)
	}
	if again := proto.Obfuscate([4]byte{0x14, 0x94, 0xee, 0x4a}, plain); !bytes.Equal(again, wire) {
		t.Fatalf("%x", again)
	}
	if mine := obfOf([4]byte{0x14, 0x94, 0xee, 0x4a}, plain); !bytes.Equal(mine, wire) {
		t.Fatalf("the test's own steps give %x", mine)
	}
	if _, err := proto.Deobfuscate([]byte{1, 2, 3}); err == nil {
		t.Error("a message shorter than its key was read")
	}
}

// FEAT-0001 R35: a message of any length, also one that ends in a block of fewer than 4 bytes.
func TestAMessageOfAnyLengthIsObfuscatedAsTheStepsSayAndGivenBack(t *testing.T) {
	for n := 0; n <= 13; n++ {
		msg := make([]byte, n)
		for i := range msg {
			msg[i] = byte(i*7 + 1)
		}
		key := [4]byte{0xff, 0x80, 0x01, byte(n)}
		wire := proto.Obfuscate(key, msg)
		if mine := obfOf(key, msg); !bytes.Equal(wire, mine) {
			t.Fatalf("%d bytes: %x != %x", n, wire, mine)
		}
		back, err := proto.Deobfuscate(wire)
		if err != nil || !bytes.Equal(back, msg) {
			t.Fatalf("%d bytes: %x %v", n, back, err)
		}
	}
}

// FEAT-0001 R35: the fields of the three messages that carry an obfuscated port.
func TestTheObfuscatedPortIsWrittenAndReadInTheMessagesThatCarryIt(t *testing.T) {
	if got, want := proto.SetListenPortObfuscated(2234, 2235), pack(u32(2), u32(2234), u32(1), u32(2235)); !bytes.Equal(got, want) {
		t.Errorf("%x", got)
	}
	if got, want := proto.SetListenPort(2234), pack(u32(2), u32(2234)); !bytes.Equal(got, want) {
		t.Errorf("a client that is not obfuscated sent %x", got)
	}
	host := ip(10, 1, 2, 3)
	for name, tail := range map[string][]byte{"16 bits": {0xbb, 0x08}, "32 bits": u32(2235)} {
		a, err := proto.ParsePeerAddress(frameOf(pack(u32(3), str("u"), host, u32(2234), u32(1), tail)))
		if err != nil || a.ObfuscationType != 1 || a.ObfuscatedPort != 2235 || a.Port != 2234 {
			t.Errorf("%s: %+v %v", name, a, err)
		}
	}
	a, err := proto.ParsePeerAddress(frameOf(pack(u32(3), str("u"), host, u32(2234), u32(0))))
	if err != nil || a.ObfuscatedPort != 0 || a.ObfuscationType != 0 {
		t.Errorf("an answer with no port: %+v %v", a, err)
	}
	c, err := proto.ParseConnectToPeer(frameOf(pack(u32(18), str("u"), str("P"), host, u32(2234), u32(7), []byte{1}, u32(1), u32(2235))))
	if err != nil || c.ObfuscationType != 1 || c.ObfuscatedPort != 2235 || c.Token != 7 {
		t.Errorf("%+v %v", c, err)
	}
	c, err = proto.ParseConnectToPeer(frameOf(pack(u32(18), str("u"), str("P"), host, u32(2234), u32(7))))
	if err != nil || c.ObfuscatedPort != 0 || c.Token != 7 {
		t.Errorf("a message with no fields after the token: %+v %v", c, err)
	}
}

// FEAT-0001 R35: a client that is not asked for obfuscation has no second listener, and one that is asked and has no listener is refused.
func TestObfuscationIsOffUnlessAskedForAndNeedsAListener(t *testing.T) {
	s, srv, _ := open(t, nil, "127.0.0.1:0")
	if s.ObfuscatedAddr() != "" {
		t.Error("a client that was not asked for obfuscation listens for it")
	}
	m := srv.nextCode(t, proto.CodeSetListenPort)
	if len(m) != 8 {
		t.Errorf("the port was announced as %x", m)
	}
	if _, err := zito.Open(context.Background(), zito.Config{Username: "u", Password: "p", Server: "127.0.0.1:1", Obfuscated: true}); err == nil {
		t.Error("obfuscation with no listener was accepted")
	}
}

// FEAT-0001 R35: the second listener, its announcement, and a peer that is answered in the same form.
func TestAPeerThatObfuscatesIsAnsweredOnTheObfuscatedPort(t *testing.T) {
	s, srv, _ := openWith(t, zito.Config{Listen: "127.0.0.1:0", ObfuscatedListen: "127.0.0.1:0", Obfuscated: true, Sharing: &zito.Sharing{Index: demoIndex(t), Description: "my crates"}})
	m := srv.nextCode(t, proto.CodeSetListenPort)
	if len(m) != 16 || binary.LittleEndian.Uint32(m[8:]) != 1 || int(binary.LittleEndian.Uint32(m[12:])) != port(t, s.ObfuscatedAddr()) || int(binary.LittleEndian.Uint32(m[4:])) != port(t, s.Addr()) {
		t.Fatalf("the ports were announced as %x", m)
	}
	conn, err := net.Dial("tcp", s.ObfuscatedAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// the first message is sent in pieces, as a slow network gives it
	first := obfOf([4]byte{9, 8, 7, 6}, proto.PeerInit("acme-peer", "P"))
	for i := 0; i < len(first); i += 3 {
		conn.Write(first[i:min(i+3, len(first))])
	}
	writeObf(t, conn, proto.UserInfoRequest())
	ui, err := proto.ParseUserInfo(readObf(t, conn))
	if err != nil || ui.Description != "my crates" {
		t.Fatalf("%+v %v", ui, err)
	}
	// a second message on the same connection has a key of its own
	writeObf(t, conn, proto.FolderContentsRequest(9, `Crates\House`))
	fc, err := proto.ParseFolderContents(readObf(t, conn))
	if err != nil || fc.Token != 9 || len(fc.Folders) != 1 {
		t.Fatalf("%+v %v", fc, err)
	}
	if st := s.Stats(); st.ObfuscatedIn != 1 || st.ObfuscatedOut != 0 {
		t.Errorf("the connections were counted as %d in and %d out", st.ObfuscatedIn, st.ObfuscatedOut)
	}
}

// FEAT-0001 R35 and R22: a length past the limit on an obfuscated connection closes it.
func TestAnObfuscatedMessageThatIsTooLongClosesTheConnection(t *testing.T) {
	s, _, _ := openWith(t, zito.Config{Listen: "127.0.0.1:0", ObfuscatedListen: "127.0.0.1:0", Obfuscated: true})
	conn, err := net.Dial("tcp", s.ObfuscatedAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	writeObf(t, conn, append(u32(proto.MaxFrame+1), 1, 2, 3))
	if !closed(conn, wait) {
		t.Error("the connection of a message past the limit stayed open")
	}
}

// FEAT-0001 R35: only the first message of a connection that is not of type P is obfuscated.
func TestAConnectionThatIsNotOfTypePIsPlainAfterItsFirstMessage(t *testing.T) {
	s, _, _ := openWith(t, zito.Config{Listen: "127.0.0.1:0", ObfuscatedListen: "127.0.0.1:0", Obfuscated: true, Sharing: &zito.Sharing{Index: demoIndex(t), Children: 5}})
	conn, err := net.Dial("tcp", s.ObfuscatedAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	writeObf(t, conn, proto.PeerInit("acme-child", "D"))
	f := frame(t, conn) // plain: a child is told its branch level
	if f[0] != proto.CodeDistributedBranchLvl {
		t.Fatalf("the first message to a child was %x", f)
	}
}

// FEAT-0001 R35: a client that takes obfuscated connections dials the obfuscated port of a peer that announces one, whichever width the server
// gives the port in.
func TestAnObfuscatingClientDialsTheObfuscatedPortOfAPeerThatHasOne(t *testing.T) {
	for _, width := range []int{2, 4} {
		t.Run(fmt.Sprintf("a port of %d bytes", width), func(t *testing.T) {
			s, srv, c := openWith(t, zito.Config{Listen: "127.0.0.1:0", ObfuscatedListen: "127.0.0.1:0", Obfuscated: true})
			plain, plainPort := listenOn(t)
			obf, obfPort := listenOn(t)
			serveObfAddress(srv, c, "acme-peer", plainPort, obfPort, width)
			go func() {
				conn := accept(t, obf)
				if user, kind, err := proto.ParsePeerInit(readObf(t, conn)); err != nil || user != "acme-me" || kind != "P" {
					t.Errorf("the first message was from %q for %q: %v", user, kind, err)
					return
				}
				if code, _ := proto.Code(readObf(t, conn)); code != proto.CodeUserInfoRequest {
					t.Errorf("the request had the code %d", code)
					return
				}
				info, _ := proto.UserInfo{Description: "obfuscated", SlotFree: true}.Marshal()
				writeObf(t, conn, info)
			}()
			ctx, cancel := context.WithTimeout(context.Background(), wait)
			defer cancel()
			ui, err := s.UserInfo(ctx, "acme-peer")
			if err != nil || ui.Description != "obfuscated" {
				t.Fatalf("%+v %v", ui, err)
			}
			if st := s.Stats(); st.ObfuscatedOut != 1 || st.ObfuscatedIn != 0 {
				t.Errorf("the connections were counted as %d out and %d in", st.ObfuscatedOut, st.ObfuscatedIn)
			}
			plain.(*net.TCPListener).SetDeadline(time.Now().Add(50 * time.Millisecond))
			if conn, err := plain.Accept(); err == nil {
				conn.Close()
				t.Error("the plain port was dialled too")
			}
		})
	}
}

// FEAT-0001 R35: a peer that does not answer on its obfuscated port is reached on its plain port.
func TestAnObfuscatingClientFallsBackToThePlainPort(t *testing.T) {
	s, srv, c := openWith(t, zito.Config{Listen: "127.0.0.1:0", ObfuscatedListen: "127.0.0.1:0", Obfuscated: true})
	plain, plainPort := listenOn(t)
	dead, deadPort := listenOn(t)
	dead.Close() // nothing listens on this port any more
	serveObfAddress(srv, c, "acme-peer", plainPort, deadPort, 2)
	go func() {
		conn := accept(t, plain)
		if user, kind := peerInit(t, conn); user != "acme-me" || kind != "P" {
			t.Errorf("the first message was from %q for %q", user, kind)
		}
		frame(t, conn)
		info, _ := proto.UserInfo{Description: "plain"}.Marshal()
		conn.Write(info)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	if ui, err := s.UserInfo(ctx, "acme-peer"); err != nil || ui.Description != "plain" {
		t.Fatalf("%+v %v", ui, err)
	}
	if got := s.Stats().ObfuscatedOut; got != 0 {
		t.Errorf("%d connections were counted as made to an obfuscated port, and none was", got)
	}
}

// FEAT-0001 R35: a client that was not asked for obfuscation ignores the obfuscated port a peer announces.
func TestAClientThatIsNotObfuscatingDialsThePlainPort(t *testing.T) {
	s, srv, c := openWith(t, zito.Config{})
	plain, plainPort := listenOn(t)
	obf, obfPort := listenOn(t)
	serveObfAddress(srv, c, "acme-peer", plainPort, obfPort, 2)
	go func() {
		conn := accept(t, plain)
		peerInit(t, conn)
		frame(t, conn)
		info, _ := proto.UserInfo{Description: "plain"}.Marshal()
		conn.Write(info)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	if ui, err := s.UserInfo(ctx, "acme-peer"); err != nil || ui.Description != "plain" {
		t.Fatalf("%+v %v", ui, err)
	}
	obf.(*net.TCPListener).SetDeadline(time.Now().Add(50 * time.Millisecond))
	if conn, err := obf.Accept(); err == nil {
		conn.Close()
		t.Error("the obfuscated port was dialled by a client that was not asked for obfuscation")
	}
}

// FEAT-0001 R35: a connection the server asks this client to open to an obfuscating peer is opened on its obfuscated port, and its first message
// is obfuscated.
func TestAConnectionTheServerAsksForIsOpenedObfuscatedToAnObfuscatingPeer(t *testing.T) {
	s, _, c := openWith(t, zito.Config{Listen: "127.0.0.1:0", ObfuscatedListen: "127.0.0.1:0", Obfuscated: true})
	_ = s
	obf, obfPort := listenOn(t)
	c.Write(pack(u32(proto.CodeConnectToPeer), str("acme-peer"), str("P"), ip(127, 0, 0, 1), u32(1), u32(4242), []byte{0}, u32(1), u32(uint32(obfPort))))
	conn := accept(t, obf)
	in, err := proto.ParseInit(readObf(t, conn))
	if err != nil || !in.Pierce || in.Token != 4242 {
		t.Fatalf("%+v %v", in, err)
	}
}
