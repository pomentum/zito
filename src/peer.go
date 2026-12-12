package src

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/pomentum/zito/src/proto"
)

// The waits of what is asked of a peer.
const (
	indirectWait = 30 * time.Second // for a peer to open a connection the server asked it to
	listWait     = 3 * time.Minute  // for a list of shared files, which can be long and slow to make
	askWait      = 30 * time.Second // for a peer's info, a folder or a place in a queue
)

// peerConn is a connection of messages to a peer. One write goes at a time.
type peerConn struct {
	net.Conn
	mu sync.Mutex
}

func (p *peerConn) send(frame []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	_ = p.SetWriteDeadline(time.Now().Add(dialWait))
	_, err := p.Write(frame)
	return err
}

// newToken is a number a peer cannot guess, for a connection or a transfer. It is never 0.
func newToken() (uint32, error) {
	for {
		var b [4]byte
		if _, err := rand.Read(b[:]); err != nil {
			return 0, err
		}
		if t := binary.LittleEndian.Uint32(b[:]); t != 0 {
			return t, nil
		}
	}
}

// handoff is a connection a peer opened that something else of the session waits for. Whoever takes it also takes its release.
type handoff struct {
	conn    net.Conn
	release func()
}

// expect registers a token that a peer will name when it connects, and gives the channel its connection comes on. cancel forgets it.
func (s *Session) expect(token uint32) (<-chan handoff, func()) {
	ch := make(chan handoff, 1)
	s.mu.Lock()
	s.awaited[token] = ch
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.awaited, token)
		s.mu.Unlock()
	}
}

// claim gives a connection to what waits for its token, once, and says whether something did.
func (s *Session) claim(token uint32, h handoff) bool {
	s.mu.Lock()
	ch, ok := s.awaited[token]
	delete(s.awaited, token)
	s.mu.Unlock()
	if !ok {
		return false
	}
	ch <- h
	return true
}

// openPeer connects to a user for a purpose: "P" for messages, "F" for a file. It dials the user's address, and when that cannot be done,
// asks the server to have the user connect, which needs a listener. release closes the connection and gives its slot back.
func (s *Session) openPeer(ctx context.Context, user, kind string) (net.Conn, func(), error) {
	if a, err := s.lookup(user); err == nil && a.Port > 0 && a.Port <= 65535 && reachable(a.IP) {
		if free, ok := s.slot(); ok {
			conn, err := s.dialPeer(ctx, a)
			if err == nil {
				release := s.attach(conn, free)
				_ = conn.SetWriteDeadline(time.Now().Add(dialWait))
				if _, err := conn.Write(proto.PeerInit(s.cfg.Username, kind)); err == nil {
					plainAfterInit(conn, kind)
					return conn, release, nil
				}
				release()
			} else {
				free()
			}
		}
	}
	if s.ln == nil {
		return nil, nil, errors.New("the user could not be reached, and this client has no listener for the user to connect to")
	}
	token, err := newToken()
	if err != nil {
		return nil, nil, err
	}
	free, ok := s.slot()
	if !ok {
		return nil, nil, errors.New("this client holds as many connections as it may")
	}
	ch, cancel := s.expect(token)
	defer cancel()
	if err := s.write(proto.ConnectToPeerRequest(token, user, kind)); err != nil {
		free()
		return nil, nil, err
	}
	timer := time.NewTimer(indirectWait)
	defer timer.Stop()
	select {
	case h := <-ch:
		plainAfterInit(h.conn, kind) // a connection the peer opened on the obfuscated port is obfuscated in its first message only, unless it is of type P
		return h.conn, func() { h.release(); free() }, nil
	case <-timer.C:
		free()
		return nil, nil, errors.New("the user did not connect when the server asked")
	case <-ctx.Done():
		free()
		return nil, nil, ctx.Err()
	case <-s.ctx.Done():
		free()
		return nil, nil, errEnded
	}
}

// servePeer reads what a peer sends on a connection of messages and answers it. user is who the peer said it is, or empty when it did not
// say. idle is how long it may say nothing.
func (s *Session) servePeer(pc *peerConn, user string, idle time.Duration) {
	for {
		_ = pc.SetReadDeadline(time.Now().Add(idle))
		payload, err := proto.ReadFrame(pc)
		if err != nil {
			return
		}
		code, err := proto.Code(payload)
		if err != nil {
			continue
		}
		switch code {
		case proto.CodeSearchResponse:
			if s.searching() {
				if r, err := proto.ParseSearchResponse(payload); err == nil {
					s.deliver(r)
				}
			}
		case proto.CodeGetShareFileList:
			s.answerBrowse(pc)
		case proto.CodeFolderContentsRequest:
			if token, folder, err := proto.ParseFolderContentsRequest(payload); err == nil {
				s.answerFolder(pc, token, folder)
			}
		case proto.CodeUserInfoRequest:
			s.answerInfo(pc)
		case proto.CodeQueueUpload:
			if p, err := proto.ParseQueueUpload(payload); err == nil && user != "" {
				s.queueUpload(pc, user, p)
			}
		case proto.CodePlaceInQueueRequest:
			if p, err := proto.ParsePlaceInQueueRequest(payload); err == nil && user != "" {
				s.answerPlace(pc, user, p)
			}
		case proto.CodeTransferRequest:
			if t, err := proto.ParseTransferRequest(payload); err == nil && user != "" {
				s.onTransferRequest(pc, user, t)
			}
		case proto.CodeTransferResponse:
			if t, err := proto.ParseTransferResponse(payload); err == nil && user != "" {
				s.onTransferResponse(user, t)
			}
		case proto.CodeUploadDenied:
			if d, err := proto.ParseUploadDenied(payload); err == nil && user != "" {
				s.onDownloadEnd(user, d.Path, ErrDenied{Reason: d.Reason})
			}
		case proto.CodeUploadFailed:
			if p, err := proto.ParseUploadFailed(payload); err == nil && user != "" {
				s.onDownloadEnd(user, p, ErrUploadFailed)
			}
		}
	}
}

func (s *Session) answerBrowse(pc *peerConn) {
	var list proto.SharedFileList
	if sh := s.cfg.Sharing; sh != nil && sh.Index != nil {
		for _, d := range sh.Index.Directories() {
			list.Public = append(list.Public, wireDir(d))
		}
	}
	if raw, err := list.Marshal(); err == nil {
		_ = pc.send(raw)
	}
}

func (s *Session) answerFolder(pc *peerConn, token uint32, folder string) {
	f := proto.FolderContents{Token: token, Folder: folder}
	if sh := s.cfg.Sharing; sh != nil && sh.Index != nil {
		if d := sh.Index.Contents(folder); len(d.Files) > 0 {
			f.Folders = append(f.Folders, wireDir(d))
		}
	}
	if raw, err := f.Marshal(); err == nil {
		_ = pc.send(raw)
	}
}

func (s *Session) answerInfo(pc *peerConn) {
	info := proto.UserInfo{Permission: proto.PermissionEveryone}
	if sh := s.cfg.Sharing; sh != nil {
		info.Description = sh.Description
		if len(sh.Picture) <= proto.MaxPicture {
			info.Picture = sh.Picture
		}
		info.UploadSlots = uint32(sh.slots())
		running, queued := s.uploadCounts()
		info.QueueSize = uint32(queued)
		info.SlotFree = running < sh.slots()
	}
	if raw, err := info.Marshal(); err == nil {
		_ = pc.send(raw)
	}
}

// ask opens a connection to a user, sends one request and reads until a message the matcher accepts arrives.
func (s *Session) ask1(ctx context.Context, user string, request []byte, wait time.Duration, want func(code uint32, payload []byte) bool) ([]byte, error) {
	if err := checkName("user", user); err != nil {
		return nil, err
	}
	conn, release, err := s.openPeer(ctx, user, "P")
	if err != nil {
		return nil, err
	}
	defer release()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	pc := &peerConn{Conn: conn}
	if err := pc.send(request); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		_ = conn.SetReadDeadline(deadline)
		payload, err := proto.ReadFrame(conn)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, err
		}
		if code, err := proto.Code(payload); err == nil && want(code, payload) {
			return payload, nil
		}
	}
}

// Browse asks a user for the list of the files they share.
func (s *Session) Browse(ctx context.Context, user string) (proto.SharedFileList, error) {
	payload, err := s.ask1(ctx, user, proto.ShareFileListRequest(), listWait, func(c uint32, _ []byte) bool { return c == proto.CodeSharedFileList })
	if err != nil {
		return proto.SharedFileList{}, err
	}
	return proto.ParseSharedFileList(payload)
}

// Folder asks a user for the files in one of their folders, named by the folder's virtual path.
func (s *Session) Folder(ctx context.Context, user, folder string) (proto.FolderContents, error) {
	if err := checkName("folder", strings.TrimRight(folder, "\\")); err != nil {
		return proto.FolderContents{}, err
	}
	token, err := newToken()
	if err != nil {
		return proto.FolderContents{}, err
	}
	payload, err := s.ask1(ctx, user, proto.FolderContentsRequest(token, folder), askWait, func(c uint32, p []byte) bool {
		if c != proto.CodeFolderContents {
			return false
		}
		f, err := proto.ParseFolderContents(p)
		return err == nil && f.Token == token
	})
	if err != nil {
		return proto.FolderContents{}, err
	}
	return proto.ParseFolderContents(payload)
}

// UserInfo asks a user for what they say of themselves: a description, a picture and their upload slots.
func (s *Session) UserInfo(ctx context.Context, user string) (proto.UserInfo, error) {
	payload, err := s.ask1(ctx, user, proto.UserInfoRequest(), askWait, func(c uint32, _ []byte) bool { return c == proto.CodeUserInfo })
	if err != nil {
		return proto.UserInfo{}, err
	}
	return proto.ParseUserInfo(payload)
}

// PlaceInQueue asks where a file stands in a user's queue of uploads.
func (s *Session) PlaceInQueue(ctx context.Context, user, path string) (uint32, error) {
	if err := checkPath(path); err != nil {
		return 0, err
	}
	payload, err := s.ask1(ctx, user, proto.PlaceInQueueRequest(path), askWait, func(c uint32, p []byte) bool {
		if c != proto.CodePlaceInQueue {
			return false
		}
		q, err := proto.ParsePlaceInQueueResponse(p)
		return err == nil && q.Path == path
	})
	if err != nil {
		return 0, err
	}
	q, err := proto.ParsePlaceInQueueResponse(payload)
	return q.Place, err
}

// checkPath refuses a path of a file that is empty, long, or has a control character.
func checkPath(p string) error {
	if p == "" || len(p) > 4096 {
		return errors.New("the path of the file is empty or too long")
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return errors.New("the path of the file has a control character in it")
		}
	}
	return nil
}
