package zito_test

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net"
	"reflect"
	"strings"
	"testing"

	"github.com/pomentum/zito/proto"
)

// ADR-0003. The bytes below, for the 11 messages a client writes, were written by the Go library soul v1.1.0 (a library for the protocol that
// zito does not use) on 2026-12-11, for the same arguments, and are kept here as they were: the new code writes the same bytes. The answer to
// a search was read with soul's reader at that time, and is checked here by its layout.

func fromHex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

// FEAT-0001 R1.
func TestWhatZitoWritesIsWhatTheLibraryItReplacedWrote(t *testing.T) {
	for _, c := range []struct {
		name string
		got  []byte
		want string
	}{
		{"login", proto.Login("acme-me", "pw"), "41000000010000000700000061636d652d6d65020000007077a000000020000000343361613730663437336665343034313364386137633239653136383233653401000000"},
		{"listen port", proto.SetListenPort(2234), "0800000002000000ba080000"},
		{"status", proto.SetStatus(proto.StatusOnline), "080000001c00000002000000"},
		{"shared", proto.SharedFoldersFiles(2, 3), "0c000000230000000200000003000000"},
		{"no parent", proto.HaveNoParent(true), "050000004700000001"},
		{"accept children", proto.AcceptChildren(false), "050000006400000000"},
		{"connect to peer", proto.ConnectToPeerRequest(9, "u", "P"), "12000000120000000900000001000000750100000050"},
		{"pierce firewall", proto.PierceFirewall(4242), "050000000092100000"},
		{"peer init", proto.PeerInit("acme-user", "P"), "17000000010900000061636d652d75736572010000005000000000"},
		{"peer address", proto.GetPeerAddress("acme-user"), "11000000030000000900000061636d652d75736572"},
		{"search", proto.Search(4242, "acme demo -dub"), "1a0000001a000000921000000e00000061636d652064656d6f202d647562"},
	} {
		if want := fromHex(c.want); !bytes.Equal(c.got, want) {
			t.Errorf("%s: %x != %x", c.name, c.got, want)
		}
	}
}

func frameOf(b []byte) []byte {
	f, err := proto.ReadFrame(bytes.NewReader(b))
	if err != nil {
		panic(err)
	}
	return f
}

func le(v uint32) []byte       { b := make([]byte, 4); binary.LittleEndian.PutUint32(b, v); return b }
func protoStr(s string) []byte { return append(le(uint32(len(s))), s...) }
func protoPack(parts ...[]byte) []byte {
	p := bytes.Join(parts, nil)
	return append(le(uint32(len(p))), p...)
}

// FEAT-0001 R1.
func TestTheFirstMessageBetweenPeersIsReadBothWays(t *testing.T) {
	user, kind, err := proto.ParsePeerInit(frameOf(proto.PeerInit("acme-user", "P")))
	if err != nil || user != "acme-user" || kind != "P" {
		t.Fatalf("%q %q %v", user, kind, err)
	}
	in, err := proto.ParseInit(frameOf(proto.PierceFirewall(4242)))
	if err != nil || !in.Pierce || in.Token != 4242 {
		t.Fatalf("%+v %v", in, err)
	}
	in, err = proto.ParseInit(frameOf(proto.PeerInit("u", "D")))
	if err != nil || in.Pierce || in.Username != "u" || in.Kind != "D" {
		t.Fatalf("%+v %v", in, err)
	}
	if _, err := proto.ParseInit([]byte{7, 1, 2}); err == nil {
		t.Error("an unknown first message was read")
	}
}

// the server's messages are written here by hand from the protocol's layout, and read
// FEAT-0001 R1.
func TestTheServersMessagesAreRead(t *testing.T) {
	// 10.1.2.3 comes with its bytes in reverse
	ip := []byte{3, 2, 1, 10}

	login, err := proto.ParseLoginResponse(frameOf(protoPack(le(1), []byte{1}, protoStr("Welcome"), ip, protoStr("0123"))))
	if err != nil || !login.OK || login.Greet != "Welcome" || !login.IP.Equal(net.IPv4(10, 1, 2, 3)) {
		t.Errorf("%+v %v", login, err)
	}
	login, err = proto.ParseLoginResponse(frameOf(protoPack(le(1), []byte{0}, protoStr("INVALIDPASS"))))
	if err != nil || login.OK || login.Reason != "INVALIDPASS" {
		t.Errorf("%+v %v", login, err)
	}
	login, err = proto.ParseLoginResponse(frameOf(protoPack(le(1), []byte{0})))
	if err != nil || login.OK || login.Reason == "" {
		t.Errorf("a refusal with no reason: %+v %v", login, err)
	}

	s, err := proto.ParseIncomingSearch(frameOf(protoPack(le(26), protoStr("some-user"), le(77), protoStr("demo one"))))
	if err != nil || s.Username != "some-user" || s.Token != 77 || s.Query != "demo one" {
		t.Errorf("%+v %v", s, err)
	}

	a, err := proto.ParsePeerAddress(frameOf(protoPack(le(3), protoStr("some-user"), ip, le(2234), le(1), le(2235))))
	if err != nil || !a.IP.Equal(net.IPv4(10, 1, 2, 3)) || a.Port != 2234 || a.ObfuscatedPort != 2235 || a.Username != "some-user" {
		t.Errorf("%+v %v", a, err)
	}

	c, err := proto.ParseConnectToPeer(frameOf(protoPack(le(18), protoStr("some-user"), protoStr("P"), ip, le(2234), le(4242), []byte{0}, le(0), le(0))))
	if err != nil || c.Username != "some-user" || c.Kind != "P" || !c.IP.Equal(net.IPv4(10, 1, 2, 3)) || c.Port != 2234 || c.Token != 4242 {
		t.Errorf("%+v %v", c, err)
	}

	p, err := proto.ParsePossibleParents(frameOf(protoPack(le(102), le(2), protoStr("a"), ip, le(1), protoStr("b"), ip, le(2))))
	if err != nil || len(p) != 2 || p[1].Username != "b" || p[1].Port != 2 || !p[0].IP.Equal(net.IPv4(10, 1, 2, 3)) {
		t.Errorf("%+v %v", p, err)
	}

	x, err := proto.ParseExcludedSearchPhrases(frameOf(protoPack(le(160), le(2), protoStr("one"), protoStr("two words"))))
	if err != nil || !reflect.DeepEqual(x, []string{"one", "two words"}) {
		t.Errorf("%+v %v", x, err)
	}

	// a search from a parent, and the same inside an embedded message, and a message of the network that is not a search
	body := append(le(0), append(protoStr("far"), append(le(9), protoStr("loop")...)...)...)
	for _, msg := range [][]byte{append([]byte{3}, body...), append([]byte{93, 3}, body...)} {
		d, isSearch, err := proto.ParseDistributedSearch(msg)
		if err != nil || !isSearch || d.Username != "far" || d.Token != 9 || d.Query != "loop" {
			t.Errorf("%+v %v %v", d, isSearch, err)
		}
	}
	if _, isSearch, err := proto.ParseDistributedSearch(append([]byte{4}, le(1)...)); isSearch || err != nil {
		t.Errorf("a message that is not a search: %v %v", isSearch, err)
	}
}

func sample() proto.SearchResponse {
	return proto.SearchResponse{
		Username: "acme-user", Token: 99, FreeSlot: true, AverageSpeed: 1000, Queue: 3,
		Files: []proto.File{
			{Name: `Crates\House\Acme - Demo One.mp3`, Size: 7000000, Extension: "mp3", Attributes: []proto.Attribute{{Code: proto.AttrBitRate, Value: 320}, {Code: proto.AttrLength, Value: 400}}},
			{Name: `Crates\House\Acme - Demo Two.flac`, Size: 30000000, Extension: "flac", Attributes: []proto.Attribute{{Code: proto.AttrSampleRate, Value: 44100}, {Code: proto.AttrBitDepth, Value: 16}}},
			{Name: `Crates\Loop.wav`, Size: 1, Extension: "wav"},
		},
		Locked: []proto.File{{Name: `Private\Acme.flac`, Size: 5, Extension: "flac"}},
	}
}

func inflate(t *testing.T, raw []byte) []byte {
	t.Helper()
	f := frameOf(raw)
	zr, err := zlib.NewReader(bytes.NewReader(f[4:]))
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// FEAT-0001 R1.
func TestAnAnswerToASearchHasTheLayoutOfTheProtocolAndIsReadBack(t *testing.T) {
	s := sample()
	raw, err := s.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	// its code, then what is compressed: the user, the token, the number of files once, each file, the free slot, the speed, the queue, 0, the
	// number of locked files and each
	file := func(name string, size uint64, ext string, attrs ...[2]uint32) []byte {
		b := append([]byte{1}, protoStr(name)...)
		b = binary.LittleEndian.AppendUint64(b, size)
		b = append(b, protoStr(ext)...)
		b = append(b, le(uint32(len(attrs)))...)
		for _, a := range attrs {
			b = append(b, le(a[0])...)
			b = append(b, le(a[1])...)
		}
		return b
	}
	want := bytes.Join([][]byte{
		protoStr("acme-user"), le(99), le(3),
		file(`Crates\House\Acme - Demo One.mp3`, 7000000, "mp3", [2]uint32{0, 320}, [2]uint32{1, 400}),
		file(`Crates\House\Acme - Demo Two.flac`, 30000000, "flac", [2]uint32{4, 44100}, [2]uint32{5, 16}),
		file(`Crates\Loop.wav`, 1, "wav"),
		{1}, le(1000), le(3), le(0), le(1), file(`Private\Acme.flac`, 5, "flac"),
	}, nil)
	if got := inflate(t, raw); !bytes.Equal(got, want) {
		t.Fatalf("\n%x\n%x", got, want)
	}
	if code := binary.LittleEndian.Uint32(frameOf(raw)); code != 9 {
		t.Errorf("code %d", code)
	}
	back, err := proto.ParseSearchResponse(frameOf(raw))
	if err != nil || !reflect.DeepEqual(back, s) {
		t.Errorf("%+v %v", back, err)
	}
}

// FEAT-0001 R1.
func TestAnAnswerThatEndsAfterTheQueueIsReadAsMany_ClientsSendIt(t *testing.T) {
	s := sample()
	s.Locked = nil
	body := inflateBody(t, s)
	body = body[:len(body)-8] // no 0, no count of locked files
	var b bytes.Buffer
	zw := zlib.NewWriter(&b)
	zw.Write(body)
	zw.Close()
	back, err := proto.ParseSearchResponse(append(le(9), b.Bytes()...))
	if err != nil || len(back.Files) != 3 || back.Locked != nil || back.Queue != 3 {
		t.Fatalf("%+v %v", back, err)
	}
}

func inflateBody(t *testing.T, s proto.SearchResponse) []byte {
	raw, err := s.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return inflate(t, raw)
}

// What comes from a stranger is read with every length bounded, and never panics.
// FEAT-0001 R2.
func TestWhatIsCutShortOrTooLargeIsAnErrorAndNeverAPanic(t *testing.T) {
	raw, _ := sample().Marshal()
	frame := frameOf(raw)
	for n := 0; n < len(frame); n++ {
		if _, err := proto.ParseSearchResponse(frame[:n]); err == nil && n < 8 {
			t.Errorf("an answer cut at %d was read", n)
		}
	}
	if _, err := proto.ReadFrame(bytes.NewReader(append(le(proto.MaxFrame+1), 1, 2, 3))); err == nil {
		t.Error("a frame past the limit was read")
	}
	if _, err := proto.ReadFrame(bytes.NewReader(append(le(100), 1, 2, 3))); err == nil {
		t.Error("a short frame was read")
	}
	bomb := append(append(le(26), le(0xffffffff)...), "x"...)
	if _, err := proto.ParseIncomingSearch(bomb); err == nil {
		t.Error("a string of 4 GB was read")
	}
	deflate := func(parts ...[]byte) []byte {
		var b bytes.Buffer
		zw := zlib.NewWriter(&b)
		zw.Write(bytes.Join(parts, nil))
		zw.Close()
		return append(le(9), b.Bytes()...)
	}
	if _, err := proto.ParseSearchResponse(deflate(protoStr("u"), le(1), le(0xffffffff))); err == nil {
		t.Error("four billion files were read")
	}
	one := append(append(append([]byte{1}, protoStr("a.mp3")...), make([]byte, 8)...), protoStr("mp3")...)
	if _, err := proto.ParseSearchResponse(deflate(protoStr("u"), le(1), le(1), one, le(0xffffffff))); err == nil {
		t.Error("four billion attributes were read")
	}
	if _, err := proto.ParseSearchResponse(append(le(9), "not zlib at all"...)); err == nil {
		t.Error("bytes that are not compressed were read")
	}
	// four billion locked files
	full := bytes.Join([][]byte{protoStr("u"), le(1), le(0), {1}, le(0), le(0), le(0), le(0xffffffff)}, nil)
	if _, err := proto.ParseSearchResponse(deflate(full)); err == nil {
		t.Error("four billion locked files were read")
	}
	if _, err := proto.ParseIncomingSearch(le(3)); err == nil || !strings.Contains(err.Error(), "expected code") {
		t.Errorf("%v", err)
	}
	if _, _, err := proto.ParsePeerInit([]byte{9}); err == nil {
		t.Error("a message of another code was read as a first message")
	}
	// parents and phrases: a count past the limit
	if _, err := proto.ParsePossibleParents(protoPack(le(102), le(0xffffffff))[4:]); err == nil {
		t.Error("four billion parents were read")
	}
	if _, err := proto.ParseExcludedSearchPhrases(protoPack(le(160), le(0xffffffff))[4:]); err == nil {
		t.Error("four billion phrases were read")
	}
	// every message of the server, cut at each length, is an error or a value and never a panic
	for _, m := range [][]byte{
		protoPack(le(1), []byte{1}, protoStr("Welcome"), []byte{1, 2, 3, 4}, protoStr("sum")),
		protoPack(le(3), protoStr("u"), []byte{1, 2, 3, 4}, le(1), le(0), le(2)),
		protoPack(le(18), protoStr("u"), protoStr("P"), []byte{1, 2, 3, 4}, le(1), le(2), []byte{0}, le(0), le(0)),
		protoPack(le(102), le(1), protoStr("p"), []byte{1, 2, 3, 4}, le(1)),
		protoPack(le(160), le(1), protoStr("p")),
		protoPack(le(26), protoStr("u"), le(1), protoStr("q")),
	} {
		f := m[4:]
		for n := 0; n <= len(f); n++ {
			proto.ParseLoginResponse(f[:n])
			proto.ParsePeerAddress(f[:n])
			proto.ParseConnectToPeer(f[:n])
			proto.ParsePossibleParents(f[:n])
			proto.ParseExcludedSearchPhrases(f[:n])
			proto.ParseIncomingSearch(f[:n])
			proto.ParseInit(f[:n])
			proto.ParseDistributedSearch(f[:n])
		}
	}
}
