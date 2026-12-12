package zito_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/proto"
	"github.com/pomentum/zito/share"
)

// directory stands in for the server's answers about where users are, and keeps the other messages the session sent.
type directory struct {
	mu    sync.Mutex
	ports map[string]int
	rest  chan []byte
}

func serveAddresses(srv *fakeServer, c net.Conn) *directory {
	d := &directory{ports: map[string]int{}, rest: make(chan []byte, 256)}
	go func() {
		for m := range srv.got {
			if code, _ := proto.Code(m); code == proto.CodeGetPeerAddress {
				user, _ := readStr(m[4:])
				d.mu.Lock()
				p, ok := d.ports[user]
				d.mu.Unlock()
				if ok {
					c.Write(pack(u32(proto.CodeGetPeerAddress), str(user), ip(127, 0, 0, 1), u32(uint32(p)), u32(0), u32(0)))
				}
				continue
			}
			d.rest <- m
		}
	}()
	return d
}

func (d *directory) set(user string, port int) {
	d.mu.Lock()
	d.ports[user] = port
	d.mu.Unlock()
}

func (d *directory) next(t *testing.T, code uint32) []byte {
	t.Helper()
	deadline := time.After(wait)
	for {
		select {
		case m := <-d.rest:
			if c, _ := proto.Code(m); c == code {
				return m
			}
		case <-deadline:
			t.Fatalf("the server was sent no message of code %d", code)
		}
	}
}

func listenOn(t *testing.T) (net.Listener, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln, port(t, ln.Addr().String())
}

func accept(t *testing.T, ln net.Listener) net.Conn {
	t.Helper()
	ln.(*net.TCPListener).SetDeadline(time.Now().Add(wait))
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func frame(t *testing.T, c net.Conn) []byte {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(wait))
	m, err := proto.ReadFrame(c)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// frameOfCode reads messages until one has the code.
func frameOfCode(t *testing.T, c net.Conn, code uint32) []byte {
	t.Helper()
	for {
		m := frame(t, c)
		if got, _ := proto.Code(m); got == code {
			return m
		}
	}
}

// peerInit reads the first message of a connection and says what it is for.
func peerInit(t *testing.T, c net.Conn) (user, kind string) {
	t.Helper()
	in, err := proto.ParseInit(frame(t, c))
	if err != nil || in.Pierce {
		t.Fatalf("the first message: %+v, %v", in, err)
	}
	return in.Username, in.Kind
}

// FEAT-0001 R29: browsing a user, asking for a folder and for a user's info.
func TestBrowsingAUserAskingForAFolderAndForUserInfo(t *testing.T) {
	s, srv, c := open(t, nil, "")
	dir := serveAddresses(srv, c)
	ln, p := listenOn(t)
	dir.set("acme-peer", p)
	list := proto.SharedFileList{Public: []proto.Directory{{Path: `Crates\House`, Files: []proto.File{{Name: "One.mp3", Size: 7, Extension: "mp3", Attributes: []proto.Attribute{{Code: proto.AttrBitRate, Value: 320}}}}}}}
	raw, _ := list.Marshal()
	info, _ := proto.UserInfo{Description: "demo", Picture: []byte{1, 2, 3}, UploadSlots: 2, QueueSize: 1, SlotFree: true, Permission: proto.PermissionEveryone}.Marshal()
	contents, _ := proto.FolderContents{Folder: `Crates\House`, Folders: list.Public}.Marshal()
	go func() {
		for i := 0; i < 3; i++ {
			conn := accept(t, ln)
			if user, kind := peerInit(t, conn); user != "acme-me" || kind != "P" {
				t.Errorf("the first message was from %q for %q", user, kind)
			}
			m := frame(t, conn)
			switch code, _ := proto.Code(m); code {
			case proto.CodeGetShareFileList:
				conn.Write(raw)
			case proto.CodeUserInfoRequest:
				conn.Write(info)
			case proto.CodeFolderContentsRequest:
				token, folder, _ := proto.ParseFolderContentsRequest(m)
				if folder != `Crates\House` {
					t.Errorf("the folder asked for was %q", folder)
				}
				f, _ := proto.FolderContents{Token: token, Folder: folder, Folders: list.Public}.Marshal()
				_ = contents
				conn.Write(f)
			}
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	got, err := s.Browse(ctx, "acme-peer")
	if err != nil || len(got.Public) != 1 || got.Public[0].Path != `Crates\House` || got.Public[0].Files[0].Name != "One.mp3" || got.Public[0].Files[0].Attributes[0].Value != 320 {
		t.Fatalf("%+v %v", got, err)
	}
	ui, err := s.UserInfo(ctx, "acme-peer")
	if err != nil || ui.Description != "demo" || !bytes.Equal(ui.Picture, []byte{1, 2, 3}) || ui.UploadSlots != 2 || !ui.SlotFree {
		t.Fatalf("%+v %v", ui, err)
	}
	fc, err := s.Folder(ctx, "acme-peer", `Crates\House`)
	if err != nil || fc.Folder != `Crates\House` || len(fc.Folders) != 1 {
		t.Fatalf("%+v %v", fc, err)
	}
}

// FEAT-0001 R29: a peer that browses this client sees virtual paths and no path of the machine.
func TestAPeerThatBrowsesSeesVirtualPathsAndNoPathOfTheMachine(t *testing.T) {
	sharing := &zito.Sharing{Index: demoIndex(t), Description: "my crates"}
	s, _, _ := open(t, sharing, "127.0.0.1:0")
	conn, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.Write(proto.PeerInit("acme-peer", "P"))
	conn.Write(proto.ShareFileListRequest())
	list, err := proto.ParseSharedFileList(frameOfCode(t, conn, proto.CodeSharedFileList))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range list.Public {
		for _, f := range d.Files {
			names = append(names, d.Path+`\`+f.Name)
		}
	}
	if len(names) != 3 || names[0] != `Crates\House\Acme - Demo One.mp3` {
		t.Fatalf("%v", names)
	}
	if bytes.Contains(frameOfBytes(list), []byte("private")) {
		t.Error("a path of the machine was listed")
	}
	conn.Write(proto.FolderContentsRequest(9, `Crates\House`))
	fc, err := proto.ParseFolderContents(frameOfCode(t, conn, proto.CodeFolderContents))
	if err != nil || fc.Token != 9 || len(fc.Folders) != 1 || len(fc.Folders[0].Files) != 2 {
		t.Fatalf("%+v %v", fc, err)
	}
	conn.Write(proto.FolderContentsRequest(10, `Elsewhere`))
	fc, _ = proto.ParseFolderContents(frameOfCode(t, conn, proto.CodeFolderContents))
	if len(fc.Folders) != 0 {
		t.Errorf("a folder that is not shared had files: %+v", fc)
	}
	conn.Write(proto.UserInfoRequest())
	ui, err := proto.ParseUserInfo(frameOfCode(t, conn, proto.CodeUserInfo))
	if err != nil || ui.Description != "my crates" || ui.UploadSlots != 2 || !ui.SlotFree {
		t.Fatalf("%+v %v", ui, err)
	}
}

func frameOfBytes(l proto.SharedFileList) []byte {
	var b bytes.Buffer
	for _, d := range l.Public {
		b.WriteString(d.Path)
		for _, f := range d.Files {
			b.WriteString(f.Name)
		}
	}
	return b.Bytes()
}

func downloadSetup(t *testing.T) (*zito.Session, *directory, net.Listener, net.Conn) {
	t.Helper()
	s, srv, c := open(t, nil, "127.0.0.1:0")
	dir := serveAddresses(srv, c)
	ln, p := listenOn(t)
	dir.set("acme-up", p)
	return s, dir, ln, c
}

// uploader plays a user who uploads: it takes the download's request, asks for it to be sent, and opens a file connection to the session.
func uploader(t *testing.T, ln net.Listener, s *zito.Session, path string, data []byte, token uint32, behave func(f net.Conn, offset uint64)) {
	t.Helper()
	go func() {
		conn := accept(t, ln)
		peerInit(t, conn)
		if got, err := proto.ParseQueueUpload(frameOfCode(t, conn, proto.CodeQueueUpload)); err != nil || got != path {
			t.Errorf("the file asked for was %q, %v", got, err)
			return
		}
		conn.Write(proto.TransferRequest{Direction: proto.DirectionUpload, Token: token, Path: path, Size: uint64(len(data))}.Marshal())
		resp, err := proto.ParseTransferResponse(frameOfCode(t, conn, proto.CodeTransferResponse))
		if err != nil || !resp.Allowed || resp.Token != token {
			t.Errorf("the answer to the request was %+v, %v", resp, err)
			return
		}
		f, err := net.Dial("tcp", s.Addr())
		if err != nil {
			t.Error(err)
			return
		}
		defer f.Close()
		f.Write(proto.PeerInit("acme-up", "F"))
		f.Write(proto.FileTicket(token))
		var ob [8]byte
		f.SetReadDeadline(time.Now().Add(wait))
		if _, err := io.ReadFull(f, ob[:]); err != nil {
			t.Error(err)
			return
		}
		offset, _ := proto.ParseFileOffset(ob[:])
		behave(f, offset)
	}()
}

// FEAT-0001 R30.
func TestADownloadQueuesTheFileAcceptsTheFileConnectionAndWritesWhatComes(t *testing.T) {
	s, _, ln, _ := downloadSetup(t)
	data := bytes.Repeat([]byte("zito demo bytes "), 5000) // 80000 bytes
	path := `Crates\House\One.mp3`
	var sentFrom uint64 = 1 << 62
	uploader(t, ln, s, path, data, 4242, func(f net.Conn, offset uint64) {
		sentFrom = offset
		f.Write(data[offset:])
	})
	var got bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	n, err := s.Download(ctx, "acme-up", path, &got, 0)
	if err != nil || n != uint64(len(data)) || !bytes.Equal(got.Bytes(), data) || sentFrom != 0 {
		t.Fatalf("%d bytes, %v, offset %d", n, err, sentFrom)
	}
}

// FEAT-0001 R30: a program that has the start of the file gets the rest.
func TestADownloadThatResumesAsksForTheRestFromTheOffset(t *testing.T) {
	s, _, ln, _ := downloadSetup(t)
	data := bytes.Repeat([]byte("0123456789"), 1000)
	path := `Crates\Two.flac`
	var sentFrom uint64
	uploader(t, ln, s, path, data, 7, func(f net.Conn, offset uint64) {
		sentFrom = offset
		f.Write(data[offset:])
	})
	var got bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	n, err := s.Download(ctx, "acme-up", path, &got, 4000)
	if err != nil || n != 6000 || !bytes.Equal(got.Bytes(), data[4000:]) || sentFrom != 4000 {
		t.Fatalf("%d bytes, %v, offset %d", n, err, sentFrom)
	}
}

// FEAT-0001 R30: a user who refuses, an upload that ends early and an offset past the end are errors.
func TestADownloadThatIsRefusedCutShortOrPastTheEndIsAnError(t *testing.T) {
	t.Run("refused", func(t *testing.T) {
		s, _, ln, _ := downloadSetup(t)
		go func() {
			conn := accept(t, ln)
			peerInit(t, conn)
			frameOfCode(t, conn, proto.CodeQueueUpload)
			conn.Write(proto.UploadDenied(`Crates\X.mp3`, proto.ReasonNotShared))
		}()
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		_, err := s.Download(ctx, "acme-up", `Crates\X.mp3`, io.Discard, 0)
		var denied zito.ErrDenied
		if !errors.As(err, &denied) || denied.Reason != proto.ReasonNotShared {
			t.Fatalf("%v", err)
		}
	})
	t.Run("cut short", func(t *testing.T) {
		s, _, ln, _ := downloadSetup(t)
		data := bytes.Repeat([]byte("a"), 1000)
		uploader(t, ln, s, `Crates\Y.mp3`, data, 9, func(f net.Conn, _ uint64) { f.Write(data[:300]) })
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		n, err := s.Download(ctx, "acme-up", `Crates\Y.mp3`, io.Discard, 0)
		if !errors.Is(err, io.ErrUnexpectedEOF) || n != 300 {
			t.Fatalf("%d bytes, %v", n, err)
		}
	})
	t.Run("past the end", func(t *testing.T) {
		s, _, ln, _ := downloadSetup(t)
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			conn := accept(t, ln)
			peerInit(t, conn)
			frameOfCode(t, conn, proto.CodeQueueUpload)
			conn.Write(proto.TransferRequest{Direction: proto.DirectionUpload, Token: 3, Path: `Crates\Z.mp3`, Size: 10}.Marshal())
			if r, _ := proto.ParseTransferResponse(frameOfCode(t, conn, proto.CodeTransferResponse)); r.Allowed {
				t.Error("an offset past the end was accepted")
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		if _, err := s.Download(ctx, "acme-up", `Crates\Z.mp3`, io.Discard, 11); err == nil {
			t.Fatal("no error")
		}
		<-finished // the stand-in peer has read the refusal before the test ends and closes its connection
	})
	t.Run("the context ends", func(t *testing.T) {
		s, _, ln, _ := downloadSetup(t)
		go func() {
			conn := accept(t, ln)
			peerInit(t, conn)
			frameOfCode(t, conn, proto.CodeQueueUpload) // queued, and never started
			time.Sleep(wait)
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		if _, err := s.Download(ctx, "acme-up", `Crates\W.mp3`, io.Discard, 0); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%v", err)
		}
	})
}

// FEAT-0001 R30: a file connection nobody waits for is closed, and so is a request nobody made.
func TestAFileConnectionNobodyWaitsForIsClosedAndATransferNobodyAskedForIsRefused(t *testing.T) {
	s, _, _ := open(t, nil, "127.0.0.1:0")
	f, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.Write(proto.PeerInit("acme-up", "F"))
	f.Write(proto.FileTicket(99))
	f.SetReadDeadline(time.Now().Add(wait))
	if _, err := f.Read(make([]byte, 1)); err == nil {
		t.Error("a connection for no transfer was kept open and answered")
	}
	p, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Write(proto.PeerInit("acme-up", "P"))
	p.Write(proto.TransferRequest{Direction: proto.DirectionUpload, Token: 5, Path: `Crates\Nothing.mp3`, Size: 1}.Marshal())
	if r, err := proto.ParseTransferResponse(frameOfCode(t, p, proto.CodeTransferResponse)); err != nil || r.Allowed || r.Token != 5 {
		t.Fatalf("%+v %v", r, err)
	}
}

func shareOneFile(t *testing.T, data []byte) (*zito.Sharing, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "real-name-on-disk.mp3")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	ix := share.NewIndex()
	ix.Set([]share.Entry{{Folder: "Crates", Rel: "House/Acme - Demo One.mp3", Path: p, Size: uint64(len(data))}})
	return &zito.Sharing{Index: ix, UploadSlots: 1}, `Crates\House\Acme - Demo One.mp3`
}

// FEAT-0001 R31.
func TestAFileOfTheIndexQueuedByAPeerIsSentFromTheOffsetThePeerAsksFor(t *testing.T) {
	data := bytes.Repeat([]byte("upload me "), 4000) // 40000 bytes
	sharing, virtual := shareOneFile(t, data)
	s, srv, c := open(t, sharing, "127.0.0.1:0")
	dir := serveAddresses(srv, c)
	dl, p := listenOn(t)
	dir.set("acme-dl", p)

	peer, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	peer.Write(proto.PeerInit("acme-dl", "P"))
	peer.Write(proto.QueueUpload(virtual))
	req, err := proto.ParseTransferRequest(frameOfCode(t, peer, proto.CodeTransferRequest))
	if err != nil || req.Direction != proto.DirectionUpload || req.Path != virtual || req.Size != uint64(len(data)) || req.Token == 0 {
		t.Fatalf("%+v %v", req, err)
	}
	peer.Write(proto.TransferReply(req.Token, true, ""))

	f := accept(t, dl)
	if user, kind := peerInit(t, f); user != "acme-me" || kind != "F" {
		t.Fatalf("the file connection opened as %q for %q", user, kind)
	}
	var tb [4]byte
	f.SetReadDeadline(time.Now().Add(wait))
	if _, err := io.ReadFull(f, tb[:]); err != nil {
		t.Fatal(err)
	}
	if tok, _ := proto.ParseFileTicket(tb[:]); tok != req.Token {
		t.Fatalf("the ticket was %d, want %d", tok, req.Token)
	}
	const from = 1000
	f.Write(proto.FileOffset(from))
	got := make([]byte, len(data)-from)
	if _, err := io.ReadFull(f, got); err != nil || !bytes.Equal(got, data[from:]) {
		t.Fatalf("the bytes sent differ: %v", err)
	}
	f.Close()

	select {
	case e := <-s.Events():
		u, ok := e.(zito.Uploaded)
		if !ok || u.Err != nil || u.User != "acme-dl" || u.Path != virtual || u.Bytes != uint64(len(data)-from) {
			t.Fatalf("%+v", e)
		}
	case <-time.After(wait):
		t.Fatal("no event told the upload ended")
	}
	if m := dir.next(t, proto.CodeSendUploadSpeed); len(m) != 8 {
		t.Errorf("%q", m)
	}
}

// FEAT-0001 R31: what the index does not hold is refused with the protocol's reason, whatever the peer writes.
func TestAFileThatIsNotInTheIndexIsRefusedWhateverThePathSays(t *testing.T) {
	sharing, _ := shareOneFile(t, []byte("x"))
	s, _, _ := open(t, sharing, "127.0.0.1:0")
	peer, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	peer.Write(proto.PeerInit("acme-dl", "P"))
	for _, p := range []string{`Crates\House\..\..\secret.txt`, `C:\Windows\win.ini`, `crates\house\acme - demo one.mp3`, `Crates\House\Acme - Demo One.mp3\`, "x\x00y"} {
		peer.Write(proto.QueueUpload(p))
		d, err := proto.ParseUploadDenied(frameOfCode(t, peer, proto.CodeUploadDenied))
		if err != nil || d.Reason != proto.ReasonNotShared {
			t.Errorf("%q: %+v %v", p, d, err)
		}
	}
}

// FEAT-0001 R31: the queue of one user is limited, and a file's place in it is told.
func TestTheQueueOfOneUserIsLimitedAndThePlaceOfAFileIsTold(t *testing.T) {
	data := []byte("queued")
	p := filepath.Join(t.TempDir(), "f.bin")
	os.WriteFile(p, data, 0o600)
	var entries []share.Entry
	for i := 0; i < 60; i++ {
		entries = append(entries, share.Entry{Folder: "Crates", Rel: "f" + string(rune('A'+i/26)) + string(rune('a'+i%26)) + ".mp3", Path: p, Size: 6})
	}
	ix := share.NewIndex()
	ix.Set(entries)
	s, _, _ := open(t, &zito.Sharing{Index: ix, UploadSlots: 1}, "127.0.0.1:0")
	peer, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	peer.Write(proto.PeerInit("acme-dl", "P"))
	// the first goes to a slot and waits for this peer's answer, which never comes; the next fifty are queued, and the one after is refused
	var denied string
	for i := 0; i < 53; i++ {
		virtual, _ := share.Virtual("Crates", "f"+string(rune('A'+i/26))+string(rune('a'+i%26))+".mp3")
		peer.Write(proto.QueueUpload(virtual))
		if i == 0 {
			frameOfCode(t, peer, proto.CodeTransferRequest)
		}
	}
	peer.SetReadDeadline(time.Now().Add(wait))
	for {
		m, err := proto.ReadFrame(peer)
		if err != nil {
			t.Fatal("no refusal came: ", err)
		}
		if code, _ := proto.Code(m); code == proto.CodeUploadDenied {
			d, _ := proto.ParseUploadDenied(m)
			denied = d.Reason
			break
		}
	}
	if denied != proto.ReasonTooMany {
		t.Fatalf("the reason was %q", denied)
	}
	// the second file is the first in the queue: place 1
	second, _ := share.Virtual("Crates", "fAb.mp3")
	peer.Write(proto.PlaceInQueueRequest(second))
	q, err := proto.ParsePlaceInQueueResponse(frameOfCode(t, peer, proto.CodePlaceInQueue))
	if err != nil || q.Path != second || q.Place != 1 {
		t.Fatalf("%+v %v", q, err)
	}
}

// FEAT-0001 R2, R22: a list that is too large or a picture that is too large is refused.
func TestAListOfFilesAndAPictureThatAreTooLargeAreRefused(t *testing.T) {
	if _, err := (proto.UserInfo{Picture: make([]byte, proto.MaxPicture+1)}).Marshal(); !errors.Is(err, proto.ErrLarge) {
		t.Errorf("a picture too large was made: %v", err)
	}
	raw, _ := proto.SharedFileList{Public: []proto.Directory{{Path: "a", Files: []proto.File{{Name: "x"}}}}}.Marshal()
	if _, err := proto.ParseSharedFileList(raw[4:12]); err == nil {
		t.Error("a cut list was read")
	}
	if _, err := proto.ParseUserInfo(pack(u32(proto.CodeUserInfo), str("d"), []byte{1}, u32(proto.MaxPicture+1))[4:]); !errors.Is(err, proto.ErrLarge) {
		t.Errorf("a picture too large was read: %v", err)
	}
}
