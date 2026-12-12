package src

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/pomentum/zito/src/proto"
)

// The limits and waits of a transfer (ADR-0005 part B).
const (
	queuePerUser = 50               // files one user may have queued with this client
	queueTotal   = 1000             // files all users together may have queued
	transferWait = 30 * time.Second // for the other side to answer a request to transfer
	fileConnWait = 60 * time.Second // for the file connection to open
	transferIdle = 60 * time.Second // a file connection that moves no byte for this long ends
	downloadIdle = 30 * time.Minute // a connection to an uploader that says nothing, while a file waits in its queue
	finishWait   = 5 * time.Second  // for the downloader to close after the last byte
	uploadChunk  = 32 << 10
)

// ErrDenied is an upload a user refused, with the reason the user gave: "File not shared.", "Cancelled", "Too many files".
type ErrDenied struct{ Reason string }

// Error says that the user refused, and why.
func (e ErrDenied) Error() string { return "the user refused the upload: " + e.Reason }

// ErrUploadFailed is an upload the user began and then said failed.
var ErrUploadFailed = errors.New("the user's upload failed")

// Uploaded is an event: an upload of this client's ended. Err is nil when the whole file went.
type Uploaded struct {
	User  string
	Path  string
	Bytes uint64
	Err   error
}

type download struct {
	req chan incomingRequest
	end chan error
}

type incomingRequest struct {
	t  proto.TransferRequest
	pc *peerConn
}

type upload struct {
	user, path string
	via        *peerConn // the connection the user queued it on
}

type uploadReply struct {
	user string
	ch   chan proto.TransferResponse
}

// uploadState is the queue of uploads and how many run.
type uploadState struct {
	mu      sync.Mutex
	queue   []*upload
	running int
}

func downloadKey(user, path string) string { return strings.ToLower(user) + "\x00" + path }

func (s *Session) uploadCounts() (running, queued int) {
	s.up.mu.Lock()
	defer s.up.mu.Unlock()
	return s.up.running, len(s.up.queue)
}

// Download asks a user to upload a file to this client and writes what arrives to w, from the byte offset on: a program that already has the
// first offset bytes passes how many, and gets the rest. It waits as long as the user's queue takes, until the context ends. It gives the
// number of bytes written. The program owns the file: zito never opens one.
func (s *Session) Download(ctx context.Context, user, path string, w io.Writer, offset uint64) (uint64, error) {
	if err := checkName("user", user); err != nil {
		return 0, err
	}
	if err := checkPath(path); err != nil {
		return 0, err
	}
	d := &download{req: make(chan incomingRequest, 1), end: make(chan error, 1)}
	key := downloadKey(user, path)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0, errEnded
	}
	if _, busy := s.downloads[key]; busy {
		s.mu.Unlock()
		return 0, errors.New("that file is already being downloaded from that user")
	}
	s.downloads[key] = d
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.downloads, key)
		s.mu.Unlock()
	}()

	conn, release, err := s.openPeer(ctx, user, "P")
	if err != nil {
		return 0, err
	}
	pc := &peerConn{Conn: conn}
	defer conn.Close()
	go func() {
		s.servePeer(pc, user, downloadIdle)
		release()
	}()
	if err := pc.send(proto.QueueUpload(path)); err != nil {
		return 0, err
	}

	var in incomingRequest
	select {
	case in = <-d.req:
	case err := <-d.end:
		return 0, err
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-s.ctx.Done():
		return 0, errEnded
	}
	t := in.t
	if offset > t.Size {
		_ = in.pc.send(proto.TransferReply(t.Token, false, proto.ReasonCancelled))
		return 0, fmt.Errorf("the offset %d is past the file's size %d", offset, t.Size)
	}
	files := make(chan handoff, 1)
	s.mu.Lock()
	if _, taken := s.fileWait[t.Token]; taken {
		s.mu.Unlock()
		_ = in.pc.send(proto.TransferReply(t.Token, false, proto.ReasonCancelled))
		return 0, errors.New("the user named a token in use")
	}
	s.fileWait[t.Token] = files
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.fileWait, t.Token)
		s.mu.Unlock()
	}()
	if err := in.pc.send(proto.TransferReply(t.Token, true, "")); err != nil {
		return 0, err
	}

	var h handoff
	timer := time.NewTimer(fileConnWait)
	defer timer.Stop()
	select {
	case h = <-files:
	case err := <-d.end:
		return 0, err
	case <-timer.C:
		return 0, errors.New("the user did not open the file connection")
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-s.ctx.Done():
		return 0, errEnded
	}
	defer h.release()
	stop := context.AfterFunc(ctx, func() { h.conn.Close() })
	defer stop()

	_ = h.conn.SetWriteDeadline(time.Now().Add(dialWait))
	if _, err := h.conn.Write(proto.FileOffset(offset)); err != nil {
		return 0, err
	}
	n, err := copyTo(w, h.conn, t.Size-offset)
	if err != nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	return n, err
}

// copyTo reads exactly size bytes from a file connection into w. A connection that ends early, or stays still, is an error.
func copyTo(w io.Writer, conn net.Conn, size uint64) (uint64, error) {
	buf := make([]byte, uploadChunk)
	var done uint64
	for done < size {
		want := uint64(len(buf))
		if size-done < want {
			want = size - done
		}
		_ = conn.SetReadDeadline(time.Now().Add(transferIdle))
		n, err := conn.Read(buf[:want])
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return done, werr
			}
			done += uint64(n)
		}
		if err != nil {
			if done == size {
				return done, nil
			}
			if errors.Is(err, io.EOF) {
				return done, io.ErrUnexpectedEOF
			}
			return done, err
		}
	}
	return done, nil
}

// acceptFile reads the transfer token a file connection opens with, and gives the connection to the download that waits for it. It says
// whether one did: if so, the download owns the connection and its release.
func (s *Session) acceptFile(conn net.Conn, release func()) bool {
	var b [4]byte
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(conn, b[:]); err != nil {
		return false
	}
	token, _ := proto.ParseFileTicket(b[:])
	s.mu.Lock()
	ch, ok := s.fileWait[token]
	delete(s.fileWait, token)
	s.mu.Unlock()
	if !ok {
		return false
	}
	ch <- handoff{conn: conn, release: release}
	return true
}

func (s *Session) onTransferRequest(pc *peerConn, user string, t proto.TransferRequest) {
	if t.Direction == proto.DirectionDownload {
		// an old way to ask for a file: the peer wants one of ours. It is queued, and the peer is told so.
		_ = pc.send(proto.TransferReply(t.Token, false, proto.ReasonQueued))
		s.queueUpload(pc, user, t.Path)
		return
	}
	s.mu.Lock()
	d := s.downloads[downloadKey(user, t.Path)]
	s.mu.Unlock()
	if d == nil {
		_ = pc.send(proto.TransferReply(t.Token, false, proto.ReasonCancelled))
		return
	}
	select {
	case d.req <- incomingRequest{t: t, pc: pc}:
	default: // a request is already waiting: the second is refused
		_ = pc.send(proto.TransferReply(t.Token, false, proto.ReasonCancelled))
	}
}

func (s *Session) onDownloadEnd(user, path string, err error) {
	s.mu.Lock()
	d := s.downloads[downloadKey(user, path)]
	s.mu.Unlock()
	if d == nil {
		return
	}
	select {
	case d.end <- err:
	default:
	}
}

func (s *Session) onTransferResponse(user string, t proto.TransferResponse) {
	s.mu.Lock()
	w := s.uploadWait[t.Token]
	if w != nil && w.user == strings.ToLower(user) {
		delete(s.uploadWait, t.Token)
	} else {
		w = nil
	}
	s.mu.Unlock()
	if w != nil {
		w.ch <- t
	}
}

// queueUpload takes a peer's request for one of the shared files. It refuses what the index does not hold and what is past the limits, and
// otherwise queues it and starts it when a slot is free.
func (s *Session) queueUpload(pc *peerConn, user, path string) {
	sh := s.cfg.Sharing
	if sh == nil || sh.Index == nil || checkPath(path) != nil {
		_ = pc.send(proto.UploadDenied(path, proto.ReasonNotShared))
		return
	}
	if _, _, ok := sh.Index.Resolve(path); !ok {
		_ = pc.send(proto.UploadDenied(path, proto.ReasonNotShared))
		return
	}
	lower := strings.ToLower(user)
	s.up.mu.Lock()
	n := 0
	for _, u := range s.up.queue {
		if strings.ToLower(u.user) == lower {
			if u.path == path {
				s.up.mu.Unlock()
				return // already queued
			}
			n++
		}
	}
	if n >= queuePerUser || len(s.up.queue) >= queueTotal {
		s.up.mu.Unlock()
		_ = pc.send(proto.UploadDenied(path, proto.ReasonTooMany))
		return
	}
	s.up.queue = append(s.up.queue, &upload{user: user, path: path, via: pc})
	s.up.mu.Unlock()
	s.startUploads()
}

func (s *Session) answerPlace(pc *peerConn, user, path string) {
	lower := strings.ToLower(user)
	s.up.mu.Lock()
	place := 0
	for i, u := range s.up.queue {
		if strings.ToLower(u.user) == lower && u.path == path {
			place = i + 1
			break
		}
	}
	s.up.mu.Unlock()
	if place > 0 {
		_ = pc.send(proto.PlaceInQueueResponse(path, uint32(place)))
	}
}

// startUploads starts queued uploads while slots are free.
func (s *Session) startUploads() {
	slots := s.cfg.Sharing.slots()
	s.up.mu.Lock()
	defer s.up.mu.Unlock()
	for s.up.running < slots && len(s.up.queue) > 0 && s.ctx.Err() == nil {
		u := s.up.queue[0]
		s.up.queue = s.up.queue[1:]
		s.up.running++
		go s.runUpload(u)
	}
}

func (s *Session) runUpload(u *upload) {
	res := Uploaded{User: u.user, Path: u.path}
	defer func() {
		s.up.mu.Lock()
		s.up.running--
		s.up.mu.Unlock()
		s.push(res)
		s.startUploads()
	}()
	fail := func(pc *peerConn, err error) {
		res.Err = err
		if pc != nil {
			_ = pc.send(proto.UploadFailed(u.path))
		}
	}

	sh := s.cfg.Sharing
	path, _, ok := sh.Index.Resolve(u.path)
	if !ok {
		_ = u.via.send(proto.UploadDenied(u.path, proto.ReasonNotShared))
		res.Err = ErrDenied{Reason: proto.ReasonNotShared}
		return
	}
	file, err := os.Open(path) // read only
	if err != nil {
		_ = u.via.send(proto.UploadDenied(u.path, proto.ReasonReadError))
		res.Err = err
		return
	}
	defer file.Close()
	fi, err := file.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		_ = u.via.send(proto.UploadDenied(u.path, proto.ReasonReadError))
		res.Err = errors.New("the file is not a regular file")
		return
	}
	size := uint64(fi.Size())

	token, err := newToken()
	if err != nil {
		res.Err = err
		return
	}
	reply := &uploadReply{user: strings.ToLower(u.user), ch: make(chan proto.TransferResponse, 1)}
	s.mu.Lock()
	s.uploadWait[token] = reply
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.uploadWait, token)
		s.mu.Unlock()
	}()

	pc := u.via
	req := proto.TransferRequest{Direction: proto.DirectionUpload, Token: token, Path: u.path, Size: size}.Marshal()
	if pc == nil || pc.send(req) != nil {
		conn, release, err := s.openPeer(s.ctx, u.user, "P")
		if err != nil {
			res.Err = err
			return
		}
		pc = &peerConn{Conn: conn}
		defer conn.Close()
		go func() {
			s.servePeer(pc, u.user, peerIdle)
			release()
		}()
		if err := pc.send(req); err != nil {
			res.Err = err
			return
		}
	}
	var resp proto.TransferResponse
	timer := time.NewTimer(transferWait)
	defer timer.Stop()
	select {
	case resp = <-reply.ch:
	case <-timer.C:
		res.Err = errors.New("the user did not answer the request to send the file")
		return
	case <-s.ctx.Done():
		res.Err = errEnded
		return
	}
	if !resp.Allowed {
		res.Err = ErrDenied{Reason: resp.Reason}
		return
	}

	fconn, frelease, err := s.openPeer(s.ctx, u.user, "F")
	if err != nil {
		fail(pc, err)
		return
	}
	defer frelease()
	stop := context.AfterFunc(s.ctx, func() { fconn.Close() })
	defer stop()
	_ = fconn.SetWriteDeadline(time.Now().Add(dialWait))
	if _, err := fconn.Write(proto.FileTicket(token)); err != nil {
		fail(pc, err)
		return
	}
	var ob [8]byte
	_ = fconn.SetReadDeadline(time.Now().Add(transferWait))
	if _, err := io.ReadFull(fconn, ob[:]); err != nil {
		fail(pc, err)
		return
	}
	offset, _ := proto.ParseFileOffset(ob[:])
	if offset > size {
		fail(pc, errors.New("the user asked for a start past the end of the file"))
		return
	}
	if _, err := file.Seek(int64(offset), io.SeekStart); err != nil {
		fail(pc, err)
		return
	}
	began := time.Now()
	sent, err := sendFile(fconn, file, size-offset, sh.UploadRate)
	res.Bytes = sent
	if err != nil {
		fail(pc, err)
		return
	}
	// the downloader closes after the last byte; the upload is over when it does, or when it has had a moment to
	_ = fconn.SetReadDeadline(time.Now().Add(finishWait))
	_, _ = io.Copy(io.Discard, io.LimitReader(fconn, 1))
	if sent > 0 {
		// a clock on some systems ticks in milliseconds, so a short upload can take no time at all: a millisecond is the least counted
		el := max(time.Since(began), time.Millisecond).Seconds()
		_ = s.write(proto.SendUploadSpeed(uint32(float64(sent) / el)))
	}
}

// sendFile writes size bytes of a file to a connection, at most rate bytes a second when rate is above 0.
func sendFile(conn net.Conn, f io.Reader, size uint64, rate int) (uint64, error) {
	buf := make([]byte, uploadChunk)
	var done uint64
	began := time.Now()
	for done < size {
		want := uint64(len(buf))
		if size-done < want {
			want = size - done
		}
		n, err := io.ReadFull(f, buf[:want])
		if err != nil {
			return done, err
		}
		_ = conn.SetWriteDeadline(time.Now().Add(transferIdle))
		if _, err := conn.Write(buf[:n]); err != nil {
			return done, err
		}
		done += uint64(n)
		if rate > 0 {
			if ahead := time.Duration(float64(done)/float64(rate)*float64(time.Second)) - time.Since(began); ahead > 0 {
				time.Sleep(ahead)
			}
		}
	}
	return done, nil
}
