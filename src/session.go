package src

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pomentum/zito/src/proto"
)

// DefaultServer is the Soulseek server's address.
const DefaultServer = "server.slsknet.org:2242"

// Config is what a session needs.
type Config struct {
	Username, Password string
	// Server is the server's host:port, DefaultServer when empty.
	Server string
	// Listen is the address this client listens on for peers, such as ":2234". The port it listens on is the one the server is told. Empty
	// means no listener: nobody can connect to this client, and the search answers that come to it have to come the other way.
	Listen string
	// Sharing, if set, lets this client answer the searches of others. Nil means it shares nothing, and says so.
	Sharing *Sharing
	// Dial opens a connection, a net.Dialer's by default. Tests give their own.
	Dial func(ctx context.Context, addr string) (net.Conn, error)
	// LoginWait is how long the server has to take the login, 20 s when 0.
	LoginWait time.Duration
	// PingEvery is how often the server is pinged while the session is open, 1 minute when 0, and never faster than every second: the server
	// asks no more often than a minute of a client.
	PingEvery time.Duration
	// RetryMin and RetryMax bound the wait of Keep before it opens a session again: 5 seconds and 5 minutes when 0. The wait doubles each time.
	RetryMin, RetryMax time.Duration
	// ParentIdle is how long a parent in the distributed network may send nothing before it is dropped and the server is asked for another,
	// 1 minute when 0. A live parent passes on many searches a second, so a silent one is a dead one.
	ParentIdle time.Duration
	// MapPort, if set, asks the router to forward the listen port to this client (NAT-PMP and UPnP). It needs Listen.
	MapPort *PortMap
	// Obfuscated turns on obfuscated peer connections: a second listener takes them, the server is told its port, and a peer that tells the
	// server it takes them is dialled on its obfuscated port first. It needs Listen. MapPort forwards the plain port only.
	Obfuscated bool
	// ObfuscatedListen is the address of the second listener, the port of Listen plus one on the same host when empty.
	ObfuscatedListen string
}

// ErrLogin is a login the server refused. Reason is what it said: INVALIDUSERNAME, INVALIDPASS, INVALIDVERSION.
type ErrLogin struct{ Reason string }

// Error says that the server refused the login, and why.
func (e ErrLogin) Error() string { return "the Soulseek server refused the login: " + e.Reason }

// ErrRelogged is the end of a session because the account logged in somewhere else: another program, or another copy of this one. A client that
// logged in again at once would put the other out, and then be put out by it, so a caller waits.
var ErrRelogged = errors.New("another program logged in to this Soulseek account")

// The limits on what one session holds at once.
const (
	maxPeers      = 64              // connections from or to peers
	maxDeliveries = 4               // answers being sent
	maxScans      = 8               // searches of others being matched against the index at once; one past it is dropped
	peerIdle      = 2 * time.Minute // a connection that says nothing for this long is closed
	dialWait      = 10 * time.Second
	pendingWait   = 30 * time.Second // how long an answer waits for a peer to connect, when it could not be reached
)

// Session is a login to the server. It is safe for use by several goroutines.
type Session struct {
	cfg  Config
	ctx  context.Context
	stop context.CancelFunc

	srv   net.Conn
	wmu   sync.Mutex // one write to the server at a time
	ln    net.Listener
	oln   net.Listener // the listener of obfuscated connections, when asked for
	slots chan struct{}
	deliv chan struct{}
	scans chan struct{}

	mu            sync.Mutex
	searches      map[uint32]chan proto.SearchResponse
	waiters       map[waitKey][]chan any
	awaited       map[uint32]chan handoff // connections a peer was asked to open, by the token it names
	fileWait      map[uint32]chan handoff // file connections a download waits for, by transfer token
	uploadWait    map[uint32]*uploadReply
	downloads     map[string]*download
	up            uploadState
	addrs         map[string][]chan proto.PeerAddress
	pending       map[uint32][]byte // answers waiting for a peer to connect to us
	excluded      []string
	privileged    []string // the list the server pushed last, which it does at login
	hasPrivileged bool
	closed        bool
	err           error

	parent    atomic.Bool // a search for a parent is under way, so that only one runs
	hasParent atomic.Bool // a parent is joined, which Stats says
	tree      tree

	mapDone chan struct{} // closed when the port mapping has been removed; nil when none was asked

	events                 chan Event
	dropped                atomic.Int64
	wishlist               atomic.Int64 // the server's time between wishlist searches, in nanoseconds
	parentMin, parentRatio atomic.Uint32

	seen, answered, failed, parents atomic.Int64
	obfOut, obfIn                   atomic.Int64
}

// Stats is what a session has done with the searches of others, for a run that watches it.
type Stats struct {
	Seen      int64 // searches of others that reached this client
	Answered  int64 // answers sent
	Failed    int64 // answers that could not be sent
	Parents   int64 // times a parent in the distributed network was joined
	HasParent bool
	Children  int // clients that take this one as their parent
	// EventsDropped is how many events were lost because the program read them too slowly.
	EventsDropped int64
	// ObfuscatedOut and ObfuscatedIn are the connections made to the obfuscated port of a peer and accepted on this client's own, which is
	// what a run on the real network counts to see that obfuscation was used.
	ObfuscatedOut, ObfuscatedIn int64
}

// Stats says what the session has done so far.
func (s *Session) Stats() Stats {
	return Stats{Seen: s.seen.Load(), Answered: s.answered.Load(), Failed: s.failed.Load(), Parents: s.parents.Load(), HasParent: s.hasParent.Load(), Children: s.tree.count(), EventsDropped: s.dropped.Load(), ObfuscatedOut: s.obfOut.Load(), ObfuscatedIn: s.obfIn.Load()}
}

// Open connects to the server and logs in. It listens for peers only when Config.Listen is set. It returns an ErrLogin if the server refuses the account.
func Open(ctx context.Context, cfg Config) (*Session, error) {
	if cfg.Obfuscated && cfg.Listen == "" {
		return nil, errors.New("obfuscated connections need Config.Listen")
	}
	if cfg.Server == "" {
		cfg.Server = DefaultServer
	}
	if cfg.LoginWait <= 0 {
		cfg.LoginWait = 20 * time.Second
	}
	if cfg.Dial == nil {
		cfg.Dial = func(ctx context.Context, addr string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", addr)
		}
	}
	srv, err := cfg.Dial(ctx, cfg.Server)
	if err != nil {
		return nil, fmt.Errorf("could not reach the Soulseek server: %w", err)
	}
	if tc, ok := srv.(*net.TCPConn); ok {
		// a server that vanished with no word (a cable, a router) is found by the system, which ends the read below
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(30 * time.Second)
	}
	runCtx, stop := context.WithCancel(context.WithoutCancel(ctx)) // the login outlives the call that opened it
	s := &Session{cfg: cfg, ctx: runCtx, stop: stop, srv: srv,
		slots: make(chan struct{}, maxPeers), deliv: make(chan struct{}, maxDeliveries), scans: make(chan struct{}, maxScans),
		searches: map[uint32]chan proto.SearchResponse{}, waiters: map[waitKey][]chan any{}, awaited: map[uint32]chan handoff{}, fileWait: map[uint32]chan handoff{}, uploadWait: map[uint32]*uploadReply{}, downloads: map[string]*download{}, events: make(chan Event, eventBuffer), addrs: map[string][]chan proto.PeerAddress{}, pending: map[uint32][]byte{}}

	fail := func(err error) (*Session, error) {
		s.Close()
		return nil, err
	}
	_ = srv.SetDeadline(time.Now().Add(cfg.LoginWait))
	if err := s.write(proto.Login(cfg.Username, cfg.Password)); err != nil {
		return fail(fmt.Errorf("the login was not sent: %w", err))
	}
	payload, err := proto.ReadFrame(srv)
	if err != nil {
		return fail(fmt.Errorf("the Soulseek server did not answer the login: %w", err))
	}
	resp, err := proto.ParseLoginResponse(payload)
	if err != nil {
		return fail(fmt.Errorf("the Soulseek server's answer to the login was not understood: %w", err))
	}
	if !resp.OK {
		return fail(ErrLogin{Reason: resp.Reason})
	}
	_ = srv.SetDeadline(time.Time{})

	port, obfPort := uint32(0), uint32(0)
	if cfg.Listen != "" {
		ln, err := net.Listen("tcp", cfg.Listen)
		if err != nil {
			return fail(fmt.Errorf("could not listen on %s for the users who answer a search: %w", cfg.Listen, err))
		}
		s.ln = ln
		if _, p, err := net.SplitHostPort(ln.Addr().String()); err == nil {
			n, _ := strconv.Atoi(p)
			port = uint32(n)
		}
		go s.accept(ln, false)
		if cfg.Obfuscated {
			addr, err := obfuscatedAddr(cfg)
			if err != nil {
				return fail(err)
			}
			oln, err := net.Listen("tcp", addr)
			if err != nil {
				return fail(fmt.Errorf("could not listen on %s for obfuscated connections: %w", addr, err))
			}
			s.oln = oln
			if _, p, err := net.SplitHostPort(oln.Addr().String()); err == nil {
				n, _ := strconv.Atoi(p)
				obfPort = uint32(n)
			}
			go s.accept(oln, true)
		}
	}
	folders, files := cfg.Sharing.Counts()
	for _, m := range [][]byte{
		listenPortMessage(port, obfPort),
		proto.SetStatus(proto.StatusOnline),
		proto.SharedFoldersFiles(uint32(folders), uint32(files)),
		proto.HaveNoParent(true),
		proto.ServerBranchRoot(cfg.Username),
		proto.ServerBranchLevel(0),
		proto.AcceptChildren(s.childLimit() > 0),
	} {
		if err := s.write(m); err != nil {
			return fail(fmt.Errorf("the login was not completed: %w", err))
		}
	}
	if cfg.MapPort != nil && s.ln != nil {
		s.mapDone = make(chan struct{})
		go s.mapPort(int(port))
	}
	go s.readServer()
	go s.pingServer()
	return s, nil
}

// ObfuscatedAddr is the address this session listens on for obfuscated connections, or empty if it does not.
func (s *Session) ObfuscatedAddr() string {
	if s.oln == nil {
		return ""
	}
	return s.oln.Addr().String()
}

// Addr is the address this session listens on, or empty if it does not.
func (s *Session) Addr() string {
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

// UpdateShared tells the server how many folders and files are shared now, after the index changed.
func (s *Session) UpdateShared() error {
	folders, files := s.cfg.Sharing.Counts()
	return s.write(proto.SharedFoldersFiles(uint32(folders), uint32(files)))
}

// Err says why the session ended, or nil while it has not.
func (s *Session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Done is closed when the session has ended.
func (s *Session) Done() <-chan struct{} { return s.ctx.Done() }

// Close ends the session: the connection to the server, the listener and every connection to a peer.
func (s *Session) Close() {
	s.end(nil)
	if s.mapDone != nil {
		select { // the router is told to drop the mapping before Close returns, for a few seconds at most
		case <-s.mapDone:
		case <-time.After(removeWait + time.Second):
		}
	}
}

func (s *Session) end(err error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.err = err
	chans := s.searches
	s.searches = map[uint32]chan proto.SearchResponse{}
	close(s.events) // under the lock push takes: nothing is sent on it after
	s.mu.Unlock()
	s.stop()
	s.srv.Close()
	if s.ln != nil {
		s.ln.Close()
	}
	if s.oln != nil {
		s.oln.Close()
	}
	for _, ch := range chans {
		close(ch)
	}
}

// Excluded gives the phrases the server told this client it drops from a search.
func (s *Session) Excluded() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.excluded...)
}

func (s *Session) write(b []byte) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_ = s.srv.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := s.srv.Write(b)
	return err
}

// Search sends a search and gives the answers that come back, until the context ends, when the channel is closed. A search that holds a
// phrase the server drops is not sent, and says so.
func (s *Session) Search(ctx context.Context, query string, token uint32) (<-chan proto.SearchResponse, error) {
	return s.startSearch(ctx, query, token, func(q string) []byte { return proto.Search(token, q) })
}

// startSearch words the query, takes the token, sends the frame the maker builds from the worded query, and gives the answers.
func (s *Session) startSearch(ctx context.Context, query string, token uint32, frame func(q string) []byte) (<-chan proto.SearchResponse, error) {
	q := Query(query)
	if q == "" {
		return nil, errors.New("the search has no word in it")
	}
	if Excluded(q, s.Excluded()) {
		return nil, errors.New("the Soulseek server does not take a search with one of those words in it")
	}
	ch := make(chan proto.SearchResponse, 256)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, errors.New("the Soulseek session has ended")
	}
	if _, taken := s.searches[token]; taken {
		s.mu.Unlock()
		return nil, errors.New("a search with that token is still under way: give each search a token of its own")
	}
	s.searches[token] = ch
	s.mu.Unlock()
	if err := s.write(frame(q)); err != nil {
		s.drop(token)
		return nil, err
	}
	go func() {
		select {
		case <-ctx.Done():
		case <-s.ctx.Done():
		}
		s.drop(token)
	}()
	return ch, nil
}

// drop ends a search: its channel is closed once, and answers that come later are left.
func (s *Session) drop(token uint32) {
	s.mu.Lock()
	ch, ok := s.searches[token]
	delete(s.searches, token)
	s.mu.Unlock()
	if ok {
		close(ch)
	}
}

// searching says whether any search is under way, so that an answer is not unpacked when nothing waits for it.
func (s *Session) searching() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.searches) > 0
}

func (s *Session) deliver(r proto.SearchResponse) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ch, ok := s.searches[r.Token]; ok {
		select {
		case ch <- r:
		default: // the reader is behind: this answer is dropped, not waited for
		}
	}
}

func (s *Session) readServer() {
	for {
		payload, err := proto.ReadFrame(s.srv)
		if err != nil {
			s.end(fmt.Errorf("the connection to the Soulseek server ended: %w", err))
			return
		}
		code, err := proto.Code(payload)
		if err != nil {
			continue
		}
		switch code {
		case proto.CodeRelogged:
			s.end(ErrRelogged)
			return
		case proto.CodeGetPeerAddress:
			if a, err := proto.ParsePeerAddress(payload); err == nil {
				s.mu.Lock()
				waiters := s.addrs[a.Username]
				delete(s.addrs, a.Username)
				s.mu.Unlock()
				for _, w := range waiters {
					w <- a
				}
			}
		case proto.CodeConnectToPeer:
			if c, err := proto.ParseConnectToPeer(payload); err == nil {
				go s.connectOut(c)
			}
		case proto.CodeFileSearch:
			if r, err := proto.ParseIncomingSearch(payload); err == nil {
				s.answer(r)
			}
		case proto.CodePossibleParents:
			if p, err := proto.ParsePossibleParents(payload); err == nil {
				go s.tryParents(p)
			}
		case proto.CodeEmbeddedMessage:
			if inner, err := proto.ParseEmbedded(payload); err == nil {
				s.fromParent(inner)
			}
		case proto.CodeResetDistributed:
			s.tree.reset()
		case proto.CodeExcludedSearchPhrases:
			if p, err := proto.ParseExcludedSearchPhrases(payload); err == nil {
				s.mu.Lock()
				s.excluded = p
				s.mu.Unlock()
			}
		default:
			s.dispatch(code, payload)
		}
	}
}

// hold keeps a connection to a peer only while the session lasts and a slot is free. It returns false, and closes the connection, when no
// slot is free.
func (s *Session) hold(conn net.Conn) (release func(), ok bool) {
	free, ok := s.slot()
	if !ok {
		conn.Close()
		return nil, false
	}
	return s.attach(conn, free), true
}

// slot takes one of the places for a connection to a peer, before a dial, so that a burst of requests to connect cannot open more than the
// limit. free gives it back.
func (s *Session) slot() (free func(), ok bool) {
	select {
	case s.slots <- struct{}{}:
		return func() { <-s.slots }, true
	default:
		return nil, false
	}
}

// attach keeps a connection only while the session lasts, and gives its slot back when released.
func (s *Session) attach(conn net.Conn, free func()) (release func()) {
	stop := context.AfterFunc(s.ctx, func() { conn.Close() })
	return func() {
		stop()
		conn.Close()
		free()
	}
}

// accept takes the connections of a listener, and serves each as a peer. On the listener of obfuscated connections each is obfuscated.
func (s *Session) accept(ln net.Listener, obfuscated bool) {
	wait := 5 * time.Millisecond
	for {
		conn, err := ln.Accept()
		if err != nil {
			// a closed listener ends it; any other error, such as no file left to open, is waited out and tried again
			if errors.Is(err, net.ErrClosed) || s.ctx.Err() != nil {
				return
			}
			select {
			case <-s.ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = min(wait*2, time.Second)
			continue
		}
		wait = 5 * time.Millisecond
		if obfuscated {
			conn = newObfConn(conn)
			s.obfIn.Add(1)
		}
		go s.peerIn(conn)
	}
}

// peerIn serves a connection a peer opened to this client.
func (s *Session) peerIn(conn net.Conn) {
	release, ok := s.hold(conn)
	if !ok {
		return
	}
	kept := false // a connection handed to a transfer is released by it
	defer func() {
		if !kept {
			release()
		}
	}()
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	payload, err := proto.ReadFrame(conn)
	if err != nil {
		return
	}
	in, err := proto.ParseInit(payload)
	if err != nil {
		return
	}
	if in.Pierce {
		s.mu.Lock()
		raw, ok := s.pending[in.Token]
		delete(s.pending, in.Token)
		s.mu.Unlock()
		if ok {
			_ = conn.SetWriteDeadline(time.Now().Add(dialWait))
			_, _ = conn.Write(raw)
			return
		}
		if s.claim(in.Token, handoff{conn: conn, release: release}) {
			kept = true // a connection this client asked the server for: whoever asked has it now
			return
		}
		// not an answer this client is waiting to send, and not one it asked for: the peer has results for a search, over a connection
		// the server asked for
		s.servePeer(&peerConn{Conn: conn}, "", peerIdle)
		return
	}
	switch in.Kind {
	case "P":
		s.servePeer(&peerConn{Conn: conn}, in.Username, peerIdle)
	case "F":
		plainAfterInit(conn, "F")
		if s.acceptFile(conn, release) {
			kept = true
		}
	case "D":
		plainAfterInit(conn, "D")
		s.serveChild(conn)
	}
}

// connectOut opens a connection the server asked for, because a peer could not reach this client.
func (s *Session) connectOut(c proto.ConnectToPeer) {
	if (c.Kind != "P" && c.Kind != "F") || c.Port <= 0 || c.Port > 65535 {
		return
	}
	if !reachable(c.IP) {
		return
	}
	free, ok := s.slot() // before the dial: a burst of requests must not open more connections than the limit
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, dialWait)
	defer cancel()
	conn, err := s.dialPeer(ctx, proto.PeerAddress{IP: c.IP, Port: c.Port, ObfuscationType: c.ObfuscationType, ObfuscatedPort: c.ObfuscatedPort})
	if err != nil {
		free()
		return
	}
	release := s.attach(conn, free)
	_ = conn.SetWriteDeadline(time.Now().Add(dialWait))
	if _, err := conn.Write(proto.PierceFirewall(c.Token)); err != nil {
		release()
		return
	}
	plainAfterInit(conn, c.Kind)
	if c.Kind == "F" {
		// the uploader sends the transfer token next, and the download that waits for it takes the connection
		if !s.acceptFile(conn, release) {
			release()
		}
		return
	}
	defer release()
	s.servePeer(&peerConn{Conn: conn}, c.Username, peerIdle)
}

// answer sends the answer to a search of another user, if there is one to send, without holding up whoever read the search.
func (s *Session) answer(r proto.IncomingSearch) {
	s.seen.Add(1)
	if s.cfg.Sharing == nil {
		return
	}
	select {
	case s.scans <- struct{}{}:
	default:
		return // as many searches are being matched as are allowed: this one is dropped, as a client far behind drops what it cannot serve
	}
	go func() {
		resp, ok := s.cfg.Sharing.Answer(s.cfg.Username, r)
		<-s.scans
		if !ok {
			return
		}
		select {
		case s.deliv <- struct{}{}:
		default:
			return // as many answers are being sent as are allowed: this one is dropped
		}
		defer func() { <-s.deliv }()
		if err := s.send(r.Username, resp); err != nil {
			s.failed.Add(1)
		} else {
			s.answered.Add(1)
		}
	}()
}

// lookup asks the server where a user is.
func (s *Session) lookup(user string) (proto.PeerAddress, error) {
	w := make(chan proto.PeerAddress, 1)
	s.mu.Lock()
	s.addrs[user] = append(s.addrs[user], w)
	s.mu.Unlock()
	forget := func() { // nobody waits any more: the entry must not stay for a name the server never answers
		s.mu.Lock()
		defer s.mu.Unlock()
		list := s.addrs[user]
		for i, c := range list {
			if c == w {
				list = append(list[:i], list[i+1:]...)
				break
			}
		}
		if len(list) == 0 {
			delete(s.addrs, user)
		} else {
			s.addrs[user] = list
		}
	}
	if err := s.write(proto.GetPeerAddress(user)); err != nil {
		forget()
		return proto.PeerAddress{}, err
	}
	timer := time.NewTimer(dialWait)
	defer timer.Stop()
	select {
	case a := <-w:
		return a, nil
	case <-timer.C:
		forget()
		return proto.PeerAddress{}, errors.New("the server did not say where the user is")
	case <-s.ctx.Done():
		forget()
		return proto.PeerAddress{}, s.ctx.Err()
	}
}

// send gives an answer to the user who searched: over a connection of this client's, or, if the user cannot be reached that way, over one
// the user opens when the server asks.
func (s *Session) send(user string, resp proto.SearchResponse) error {
	raw, err := resp.Marshal()
	if err != nil {
		return err
	}
	if a, err := s.lookup(user); err == nil && a.Port > 0 && a.Port <= 65535 && reachable(a.IP) {
		conn, err := s.dialPeer(s.ctx, a)
		if err == nil {
			defer conn.Close()
			defer context.AfterFunc(s.ctx, func() { conn.Close() })() // a delivery ends with the session
			_ = conn.SetWriteDeadline(time.Now().Add(dialWait))
			if _, err := conn.Write(proto.PeerInit(s.cfg.Username, "P")); err != nil {
				return err
			}
			_, err = conn.Write(raw)
			return err
		}
	}
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return err
	}
	token := binary.LittleEndian.Uint32(b[:])
	s.mu.Lock()
	s.pending[token] = raw
	s.mu.Unlock()
	time.AfterFunc(pendingWait, func() {
		s.mu.Lock()
		delete(s.pending, token)
		s.mu.Unlock()
	})
	return s.write(proto.ConnectToPeerRequest(token, user, "P"))
}

// tryParents joins the distributed network under one of the clients the server proposed, and answers the searches that reach it from there.
// It holds one parent at a time and tells the server when it has none, so that the server proposes more. When a parent goes, it goes on with the
// candidates of the list it has not tried.
func (s *Session) tryParents(parents []proto.Parent) {
	if s.cfg.Sharing == nil || !s.parent.CompareAndSwap(false, true) {
		return
	}
	defer s.parent.Store(false)
	parentIdle := s.cfg.ParentIdle
	if parentIdle <= 0 {
		parentIdle = time.Minute
	}
	indirect := maxIndirectParents
	for _, p := range parents {
		if p.Port <= 0 || p.Port > 65535 || !reachable(p.IP) {
			continue
		}
		free, ok := s.slot()
		if !ok {
			return
		}
		conn, release, err := s.reachParent(p, free, &indirect)
		if err != nil {
			continue
		}
		_ = s.write(proto.HaveNoParent(false))
		s.parents.Add(1)
		s.tree.setParent(conn)
		s.hasParent.Store(true)
		for {
			_ = conn.SetReadDeadline(time.Now().Add(parentIdle))
			payload, err := proto.ReadFrame(conn)
			if err != nil {
				break
			}
			s.fromParent(payload)
		}
		s.hasParent.Store(false)
		s.tree.lostParent(s.cfg.Username)
		release()
		if s.ctx.Err() != nil {
			return
		}
		// the server is told at once, and the candidates of this list that were not tried are tried next: a parent leaves often, and a list holds up to 10
		_ = s.write(proto.HaveNoParent(true))
	}
}

// maxIndirectParents is how many clients of one list of candidate parents are asked, through the server, to connect to this client after
// the direct connection to them failed. Each asks for up to indirectWait, and the list can hold 100.
const maxIndirectParents = 3

// reachParent opens a connection to a candidate parent and says who this client is. It dials the address the server gave. When that fails,
// and this client listens, it asks the server to have the candidate connect, as it does for any peer it cannot dial, for as many
// candidates as *indirect says. On an error it has given the slot back; on success release gives it back.
func (s *Session) reachParent(p proto.Parent, free func(), indirect *int) (net.Conn, func(), error) {
	ctx, cancel := context.WithTimeout(s.ctx, dialWait)
	conn, err := s.cfg.Dial(ctx, net.JoinHostPort(p.IP.String(), strconv.Itoa(p.Port)))
	cancel()
	if err == nil {
		release := s.attach(conn, free)
		_ = conn.SetWriteDeadline(time.Now().Add(dialWait))
		if _, err := conn.Write(proto.PeerInit(s.cfg.Username, "D")); err != nil {
			release()
			return nil, nil, err
		}
		return conn, release, nil
	}
	if s.ln == nil || *indirect <= 0 || p.Username == "" {
		free()
		return nil, nil, err
	}
	*indirect--
	token, terr := newToken()
	if terr != nil {
		free()
		return nil, nil, terr
	}
	ch, forget := s.expect(token)
	defer forget()
	if werr := s.write(proto.ConnectToPeerRequest(token, p.Username, "D")); werr != nil {
		free()
		return nil, nil, werr
	}
	timer := time.NewTimer(indirectWait)
	defer timer.Stop()
	select {
	case h := <-ch:
		plainAfterInit(h.conn, "D")
		return h.conn, func() { h.release(); free() }, nil
	case <-timer.C:
		free()
		return nil, nil, errors.New("the candidate parent did not connect when the server asked")
	case <-s.ctx.Done():
		free()
		return nil, nil, errEnded
	}
}

// reachable says an address a peer or the server named is one worth dialing: it is there, and is not the unspecified address (0.0.0.0) or a
// multicast one. A loopback or private address is not refused here, since a program may use zito on a network of its own: a program that
// does not want zito to dial this machine gives Config.Dial one that refuses it.
func reachable(ip net.IP) bool {
	return ip != nil && !ip.IsUnspecified() && !ip.IsMulticast()
}

// pingServer sends ServerPing while the session is open. A write that fails ends the session, so a program that waits on Done opens another.
func (s *Session) pingServer() {
	every := s.cfg.PingEvery
	if every <= 0 {
		every = time.Minute
	}
	every = max(every, time.Second)
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if err := s.write(proto.ServerPing()); err != nil && s.ctx.Err() == nil {
				s.end(fmt.Errorf("the Soulseek server could not be pinged: %w", err))
				return
			}
		case <-s.ctx.Done():
			return
		}
	}
}

// obfuscatedAddr is the address the listener of obfuscated connections takes: the one given, or the port of Listen plus one.
func obfuscatedAddr(cfg Config) (string, error) {
	if cfg.ObfuscatedListen != "" {
		return cfg.ObfuscatedListen, nil
	}
	host, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return "", fmt.Errorf("Config.Listen is not an address: %w", err)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n >= 65535 {
		return "", errors.New("Config.ObfuscatedListen is needed: the listen port has no port after it")
	}
	return net.JoinHostPort(host, strconv.Itoa(n+1)), nil
}

// listenPortMessage tells the server the ports: the second one only when there is a listener for obfuscated connections.
func listenPortMessage(port, obfPort uint32) []byte {
	if obfPort == 0 {
		return proto.SetListenPort(port)
	}
	return proto.SetListenPortObfuscated(port, obfPort)
}

// dialPeer opens a connection to a peer at an address the server gave. When this client takes obfuscated connections and the peer says it
// does too, the obfuscated port is dialled first, and the plain port if that does not answer. A connection to an obfuscated port is an
// obfConn.
func (s *Session) dialPeer(ctx context.Context, a proto.PeerAddress) (net.Conn, error) {
	if s.cfg.Obfuscated && a.ObfuscationType == proto.ObfuscationRotated && a.ObfuscatedPort > 0 && a.ObfuscatedPort <= 65535 {
		dctx, cancel := context.WithTimeout(ctx, dialWait)
		conn, err := s.cfg.Dial(dctx, net.JoinHostPort(a.IP.String(), strconv.Itoa(a.ObfuscatedPort)))
		cancel()
		if err == nil {
			s.obfOut.Add(1)
			return newObfConn(conn), nil
		}
	}
	if a.Port <= 0 || a.Port > 65535 {
		return nil, errors.New("the peer has no port to dial")
	}
	dctx, cancel := context.WithTimeout(ctx, dialWait)
	defer cancel()
	return s.cfg.Dial(dctx, net.JoinHostPort(a.IP.String(), strconv.Itoa(a.Port)))
}
