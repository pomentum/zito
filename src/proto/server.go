package proto

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"net"
)

// The codes of the server messages the library reads and writes.
const (
	CodeLogin              = 1
	CodeSetListenPort      = 2
	CodeConnectToPeer      = 18
	CodeSetStatus          = 28
	CodeSharedFoldersFiles = 35
	CodeHaveNoParent       = 71
	CodeAcceptChildren     = 100
	CodePossibleParents    = 102
	CodeBranchLevel        = 126 // the server's code for this client's level in the distributed network
	CodeBranchRoot         = 127 // the server's code for the root of this client's branch
	// CodeRelogged is the server telling this client that its account logged in somewhere else. It has no fields.
	CodeRelogged = 41
)

// The version a client says it is. The server refuses a version it does not know, so these are the pair other clients are accepted with.
const (
	VersionMajor = 160
	VersionMinor = 1
)

// StatusOnline is the status a client sets once it is logged in.
const StatusOnline = 2

// Login is the first message to the server: the account, the version and a sum of the account that the server checks.
func Login(username, password string) []byte {
	var w writer
	w.u32(CodeLogin)
	w.str(username)
	w.str(password)
	w.u32(VersionMajor)
	sum := md5.Sum([]byte(username + password))
	w.str(hex.EncodeToString(sum[:]))
	w.u32(VersionMinor)
	return Pack(w.Bytes())
}

// LoginResponse is the server's answer to Login.
type LoginResponse struct {
	OK     bool
	Greet  string
	IP     net.IP
	Reason string // when not OK: INVALIDUSERNAME, INVALIDPASS, INVALIDVERSION, or what else the server said
}

// ParseLoginResponse reads the answer from a message without its length.
func ParseLoginResponse(payload []byte) (LoginResponse, error) {
	r := &reader{r: bytes.NewReader(payload)}
	if code := r.u32(); r.err == nil && code != CodeLogin {
		return LoginResponse{}, codeError(CodeLogin, code)
	}
	var l LoginResponse
	l.OK = r.bool()
	if !l.OK {
		l.Reason = r.str()
		if r.err != nil {
			// a refusal with no reason is still a refusal
			return LoginResponse{Reason: "no reason given"}, nil
		}
		return l, nil
	}
	l.Greet = r.str()
	var ip [4]byte
	r.fill(ip[:])
	l.IP = net.IPv4(ip[3], ip[2], ip[1], ip[0]).To4()
	r.str() // a sum of the password, which zito does not check
	if r.err != nil {
		return LoginResponse{}, r.err
	}
	return l, nil
}

func oneU32(code, v uint32) []byte {
	var w writer
	w.u32(code)
	w.u32(v)
	return Pack(w.Bytes())
}

func oneBool(code uint32, v bool) []byte {
	var w writer
	w.u32(code)
	w.bool(v)
	return Pack(w.Bytes())
}

// SetListenPort tells the server which port this client listens on for peers.
func SetListenPort(port uint32) []byte { return oneU32(CodeSetListenPort, port) }

// SetListenPortObfuscated tells the server the port this client listens on and a second port that takes obfuscated connections, of the type
// ObfuscationRotated.
func SetListenPortObfuscated(port, obfuscatedPort uint32) []byte {
	return msg(CodeSetListenPort, func(w *writer) { w.u32(port); w.u32(ObfuscationRotated); w.u32(obfuscatedPort) })
}

// SetStatus tells the server the user's status.
func SetStatus(status uint32) []byte { return oneU32(CodeSetStatus, status) }

// SharedFoldersFiles tells the server how many folders and files this client shares.
func SharedFoldersFiles(folders, files uint32) []byte {
	var w writer
	w.u32(CodeSharedFoldersFiles)
	w.u32(folders)
	w.u32(files)
	return Pack(w.Bytes())
}

// HaveNoParent tells the server whether this client has no parent in the distributed network: while it has none, the server sends it
// candidates for one.
func HaveNoParent(none bool) []byte { return oneBool(CodeHaveNoParent, none) }

// ServerBranchLevel tells the server this client's level in the distributed network: 0 while it has no parent.
func ServerBranchLevel(level uint32) []byte {
	var w writer
	w.u32(CodeBranchLevel)
	w.u32(level)
	return Pack(w.Bytes())
}

// ServerBranchRoot tells the server the user at the root of this client's branch: this client's own name while it has no parent.
func ServerBranchRoot(root string) []byte {
	var w writer
	w.u32(CodeBranchRoot)
	w.str(root)
	return Pack(w.Bytes())
}

// AcceptChildren tells the server whether this client takes other clients as its children in the distributed network.
func AcceptChildren(accept bool) []byte { return oneBool(CodeAcceptChildren, accept) }

// ConnectToPeerRequest asks the server to tell a user to connect to this client, for a user this client could not connect to.
func ConnectToPeerRequest(token uint32, username, kind string) []byte {
	var w writer
	w.u32(CodeConnectToPeer)
	w.u32(token)
	w.str(username)
	w.str(kind)
	return Pack(w.Bytes())
}

// ConnectToPeer is the server telling this client that a user asks it to connect to them.
type ConnectToPeer struct {
	Username string
	Kind     string
	IP       net.IP
	Port     int
	Token    uint32
	// ObfuscationType and ObfuscatedPort say that the user takes obfuscated connections, and on which port. They are 0 when the message has
	// no such fields.
	ObfuscationType uint32
	ObfuscatedPort  int
}

// ParseConnectToPeer reads it from a message without its length.
func ParseConnectToPeer(payload []byte) (ConnectToPeer, error) {
	r := &reader{r: bytes.NewReader(payload)}
	if code := r.u32(); r.err == nil && code != CodeConnectToPeer {
		return ConnectToPeer{}, codeError(CodeConnectToPeer, code)
	}
	var c ConnectToPeer
	c.Username, c.Kind = r.str(), r.str()
	var ip [4]byte
	r.fill(ip[:])
	c.IP = net.IPv4(ip[3], ip[2], ip[1], ip[0]).To4()
	c.Port = int(r.u32())
	c.Token = r.u32()
	if r.err != nil {
		return ConnectToPeer{}, r.err
	}
	if r.left() >= 9 { // privileged, the type of obfuscation and its port
		r.u8()
		c.ObfuscationType = r.u32()
		c.ObfuscatedPort = int(r.u32())
		if r.err != nil {
			return ConnectToPeer{}, r.err
		}
	}
	return c, nil
}

// Parent is a client the server proposes as a parent in the distributed network.
type Parent struct {
	Username string
	IP       net.IP
	Port     int
}

// MaxParents is the most parents read from one message.
const MaxParents = 100

// ParsePossibleParents reads the server's list of parents from a message without its length.
func ParsePossibleParents(payload []byte) ([]Parent, error) {
	r := &reader{r: bytes.NewReader(payload)}
	if code := r.u32(); r.err == nil && code != CodePossibleParents {
		return nil, codeError(CodePossibleParents, code)
	}
	n := r.u32()
	if r.err == nil && n > MaxParents {
		return nil, ErrLarge
	}
	var out []Parent
	for i := uint32(0); i < n && r.err == nil; i++ {
		p := Parent{Username: r.str()}
		var ip [4]byte
		r.fill(ip[:])
		p.IP = net.IPv4(ip[3], ip[2], ip[1], ip[0]).To4()
		p.Port = int(r.u32())
		out = append(out, p)
	}
	if r.err != nil {
		return nil, r.err
	}
	return out, nil
}

// Code reads the code of a server message or of a peer message, which is the first four bytes after the length.
func Code(payload []byte) (uint32, error) {
	if len(payload) < 4 {
		return 0, ErrShort
	}
	return uint32(payload[0]) | uint32(payload[1])<<8 | uint32(payload[2])<<16 | uint32(payload[3])<<24, nil
}

// PierceFirewall is the first message on a connection a client opened because the server told it a user asked: it carries the token the
// server gave.
func PierceFirewall(token uint32) []byte {
	var w writer
	w.u8(CodePierceFirewall)
	w.u32(token)
	return Pack(w.Bytes())
}

// CodePierceFirewall is the one-byte code of PierceFirewall.
const CodePierceFirewall = 0

// Init is the first message a peer sends on a connection to this client: PeerInit, or PierceFirewall.
type Init struct {
	Pierce   bool   // PierceFirewall: Token says which request this answers
	Token    uint32 // for PierceFirewall
	Username string // for PeerInit
	Kind     string // for PeerInit: "P", "F" or "D"
}

// ParseInit reads the first message on a connection from a message without its length.
func ParseInit(payload []byte) (Init, error) {
	if len(payload) < 1 {
		return Init{}, ErrShort
	}
	switch payload[0] {
	case CodePierceFirewall:
		r := &reader{r: bytes.NewReader(payload[1:])}
		t := r.u32()
		if r.err != nil {
			return Init{}, r.err
		}
		return Init{Pierce: true, Token: t}, nil
	case CodePeerInit:
		user, kind, err := ParsePeerInit(payload)
		if err != nil {
			return Init{}, err
		}
		return Init{Username: user, Kind: kind}, nil
	}
	return Init{}, errors.New("proto: not a first message between peers")
}

// The codes of the distributed messages, one byte each.
const (
	CodeDistributedSearch   = 3
	CodeDistributedEmbedded = 93
)

// ParseDistributedSearch reads a message from a parent in the distributed network. It says whether the message is a search: the other
// messages of that network (the branch level and root, the child depth) are not used by this client and are left, with no error.
func ParseDistributedSearch(payload []byte) (s IncomingSearch, isSearch bool, err error) {
	if len(payload) < 1 {
		return IncomingSearch{}, false, ErrShort
	}
	body := payload[1:]
	switch payload[0] {
	case CodeDistributedEmbedded:
		// an embedded message carries another distributed message: a search from the root of the branch
		if len(body) < 1 {
			return IncomingSearch{}, false, ErrShort
		}
		if body[0] != CodeDistributedSearch {
			return IncomingSearch{}, false, nil
		}
		body = body[1:]
	case CodeDistributedSearch:
	default:
		return IncomingSearch{}, false, nil
	}
	r := &reader{r: bytes.NewReader(body)}
	r.u32() // unknown, 0
	s = IncomingSearch{Username: r.str(), Token: r.u32(), Query: r.str()}
	if r.err != nil {
		return IncomingSearch{}, false, r.err
	}
	return s, true, nil
}

// CodeExcludedSearchPhrases is the server's list of phrases it drops from a search.
const CodeExcludedSearchPhrases = 160

// MaxPhrases is the most phrases read from one message.
const MaxPhrases = 1000

// ParseExcludedSearchPhrases reads the phrases the server does not take in a search, from a message without its length. A client that sends
// one is wasting a search the server drops.
func ParseExcludedSearchPhrases(payload []byte) ([]string, error) {
	r := &reader{r: bytes.NewReader(payload)}
	if code := r.u32(); r.err == nil && code != CodeExcludedSearchPhrases {
		return nil, codeError(CodeExcludedSearchPhrases, code)
	}
	n := r.u32()
	if r.err == nil && n > MaxPhrases {
		return nil, ErrLarge
	}
	var out []string
	for i := uint32(0); i < n && r.err == nil; i++ {
		out = append(out, r.str())
	}
	if r.err != nil {
		return nil, r.err
	}
	return out, nil
}

// The other codes of the distributed network, one byte each, and the server's two messages about it.
const (
	CodeDistributedPing       = 0
	CodeDistributedBranchLvl  = 4
	CodeDistributedBranchRoot = 5
	CodeDistributedChildDepth = 7
	CodeEmbeddedMessage       = 93  // the server's message to a branch root: a distributed message inside
	CodeResetDistributed      = 130 // the server's order to drop the parent and every child
)

// BranchLevel is the first message to a child: the sender's level in the tree, 0 for a root. The child's own level is one more.
func BranchLevel(level uint32) []byte {
	var w writer
	w.u8(CodeDistributedBranchLvl)
	w.u32(level)
	return Pack(w.Bytes())
}

// BranchRoot names the root of the sender's branch. It follows BranchLevel when the level is not 0.
func BranchRoot(root string) []byte {
	var w writer
	w.u8(CodeDistributedBranchRoot)
	w.str(root)
	return Pack(w.Bytes())
}

// Branch is what a parent says of its place in the tree.
type Branch struct {
	Level uint32 // for BranchLevel
	Root  string // for BranchRoot
}

// ParseBranch reads a BranchLevel or a BranchRoot from a distributed message without its length, and says which it was: 'l', 'r', or 0 when
// the message is neither.
func ParseBranch(payload []byte) (b Branch, kind byte, err error) {
	if len(payload) < 1 {
		return Branch{}, 0, ErrShort
	}
	r := &reader{r: bytes.NewReader(payload[1:])}
	switch payload[0] {
	case CodeDistributedBranchLvl:
		b.Level = r.u32()
		kind = 'l'
	case CodeDistributedBranchRoot:
		b.Root = r.str()
		kind = 'r'
	default:
		return Branch{}, 0, nil
	}
	if r.err != nil {
		return Branch{}, 0, r.err
	}
	return b, kind, nil
}

// ParseEmbedded reads the server's message to a branch root and gives the distributed message inside it, which starts with its one-byte
// code. A root answers it as a search that came from a parent, and passes it on to its children as it is.
func ParseEmbedded(payload []byte) ([]byte, error) {
	if code, err := Code(payload); err != nil {
		return nil, err
	} else if code != CodeEmbeddedMessage {
		return nil, codeError(CodeEmbeddedMessage, code)
	}
	if len(payload) < 5 {
		return nil, ErrShort
	}
	return payload[4:], nil
}
