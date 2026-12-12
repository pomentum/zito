// Package proto is the code of github.com/pomentum/zito/proto, which forwards every name exported here (ADR-0001).
package proto

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
)

// The limits on what is read.
const (
	// MaxFrame is the longest message read, in bytes after its length.
	MaxFrame = 16 << 20
	// MaxString is the longest string read.
	MaxString = 64 << 10
	// MaxFiles is the most files read in one answer.
	MaxFiles = 100000
	// MaxAttributes is the most attributes read for one file.
	MaxAttributes = 64
)

// The codes of the messages in this package.
const (
	// CodeGetPeerAddress is a server message, both ways.
	CodeGetPeerAddress = 3
	// CodeFileSearch is a server message: from the client it carries a token and a query, from the server a user name, a token and a query.
	CodeFileSearch = 26
	// CodeSearchResponse is a peer message.
	CodeSearchResponse = 9
	// CodePeerInit is the one-byte code of the first message a client sends on a connection it opened to a peer.
	CodePeerInit = 1
)

// ErrShort is a message that ends before its fields do, or a length that is more than what follows.
var ErrShort = errors.New("proto: the message is cut short")

// ErrLarge is a length that is past a limit.
var ErrLarge = errors.New("proto: a length is past its limit")

// Pack puts the length in front of a message.
func Pack(payload []byte) []byte {
	out := make([]byte, 4, 4+len(payload))
	binary.LittleEndian.PutUint32(out, uint32(len(payload)))
	return append(out, payload...)
}

// ReadFrame reads one message from a stream and gives it without its length. A length past MaxFrame is refused before anything is read, and the
// body is held only as far as it has arrived. A message cut short is ErrShort; any other error of the stream is returned as it is.
func ReadFrame(r io.Reader) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(head[:])
	if n > MaxFrame {
		return nil, ErrLarge
	}
	// The body is read as it arrives and not allocated from its length: a stranger who sends a length and nothing after it holds nothing.
	var payload bytes.Buffer
	if _, err := io.CopyN(&payload, r, int64(n)); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, ErrShort
		}
		return nil, err // a timeout or a closed connection says so
	}
	return payload.Bytes(), nil
}

type writer struct{ bytes.Buffer }

func (w *writer) u8(v uint8)   { w.WriteByte(v) }
func (w *writer) u32(v uint32) { var b [4]byte; binary.LittleEndian.PutUint32(b[:], v); w.Write(b[:]) }
func (w *writer) u64(v uint64) { var b [8]byte; binary.LittleEndian.PutUint64(b[:], v); w.Write(b[:]) }
func (w *writer) str(s string) { w.u32(uint32(len(s))); w.WriteString(s) }
func (w *writer) bool(v bool) {
	if v {
		w.u8(1)
	} else {
		w.u8(0)
	}
}

// reader reads fields, and keeps the first error: the fields after it are zero.
type reader struct {
	r   io.Reader
	err error
}

func (r *reader) fill(b []byte) {
	if r.err != nil {
		return
	}
	if _, err := io.ReadFull(r.r, b); err != nil {
		r.err = ErrShort
	}
}
func (r *reader) u8() uint8   { var b [1]byte; r.fill(b[:]); return b[0] }
func (r *reader) u32() uint32 { var b [4]byte; r.fill(b[:]); return binary.LittleEndian.Uint32(b[:]) }
func (r *reader) u64() uint64 { var b [8]byte; r.fill(b[:]); return binary.LittleEndian.Uint64(b[:]) }
func (r *reader) bool() bool  { return r.u8() == 1 }
func (r *reader) str() string {
	n := r.u32()
	if r.err != nil {
		return ""
	}
	if n > MaxString {
		r.err = ErrLarge
		return ""
	}
	b := make([]byte, n)
	r.fill(b)
	return string(b)
}

// codeError is a message of another code than the one asked for.
func codeError(want, got uint32) error {
	return fmt.Errorf("proto: expected code %d, got %d", want, got)
}

// GetPeerAddress asks the server where a user is.
func GetPeerAddress(username string) []byte {
	var w writer
	w.u32(CodeGetPeerAddress)
	w.str(username)
	return Pack(w.Bytes())
}

// PeerAddress is the server's answer to GetPeerAddress.
type PeerAddress struct {
	Username string
	IP       net.IP
	Port     int
	// ObfuscationType is 0 for none and ObfuscationRotated, and ObfuscatedPort is the port that takes obfuscated connections, 0 if none.
	ObfuscationType uint32
	ObfuscatedPort  int
}

// ParsePeerAddress reads the answer from a message without its length.
func ParsePeerAddress(payload []byte) (PeerAddress, error) {
	r := &reader{r: bytes.NewReader(payload)}
	if code := r.u32(); r.err == nil && code != CodeGetPeerAddress {
		return PeerAddress{}, codeError(CodeGetPeerAddress, code)
	}
	var a PeerAddress
	a.Username = r.str()
	var ip [4]byte
	r.fill(ip[:])
	a.IP = net.IPv4(ip[3], ip[2], ip[1], ip[0]).To4() // the address comes with its bytes in reverse
	a.Port = int(r.u32())
	a.ObfuscationType = r.u32()
	// the port of an obfuscated connection is 16 bits in the protocol's description of this answer and 32 in the other messages that carry
	// one, so either width is read, and an answer with nothing after the type has none
	switch r.left() {
	case 2:
		var b [2]byte
		r.fill(b[:])
		a.ObfuscatedPort = int(binary.LittleEndian.Uint16(b[:]))
	case 4:
		a.ObfuscatedPort = int(r.u32())
	}
	if r.err != nil {
		return PeerAddress{}, r.err
	}
	return a, nil
}

// Search is a search the client sends to the server.
func Search(token uint32, query string) []byte {
	var w writer
	w.u32(CodeFileSearch)
	w.u32(token)
	w.str(query)
	return Pack(w.Bytes())
}

// IncomingSearch is a search another user made, as the server passes it on.
type IncomingSearch struct {
	Username string
	Token    uint32
	Query    string
}

// ParseIncomingSearch reads it from a message without its length.
func ParseIncomingSearch(payload []byte) (IncomingSearch, error) {
	r := &reader{r: bytes.NewReader(payload)}
	if code := r.u32(); r.err == nil && code != CodeFileSearch {
		return IncomingSearch{}, codeError(CodeFileSearch, code)
	}
	s := IncomingSearch{Username: r.str(), Token: r.u32(), Query: r.str()}
	if r.err != nil {
		return IncomingSearch{}, r.err
	}
	return s, nil
}

// PeerInit is the first message on a connection a client opened to a peer: who it is, and what the connection is for ("P" for messages, "F" for
// a file, "D" for the distributed network).
func PeerInit(own, kind string) []byte {
	var w writer
	w.u8(CodePeerInit)
	w.str(own)
	w.str(kind)
	w.u32(0)
	return Pack(w.Bytes())
}

// ParsePeerInit reads it from a message without its length.
func ParsePeerInit(payload []byte) (username, kind string, err error) {
	r := &reader{r: bytes.NewReader(payload)}
	if code := r.u8(); r.err == nil && code != CodePeerInit {
		return "", "", codeError(CodePeerInit, uint32(code))
	}
	username, kind = r.str(), r.str()
	r.u32()
	return username, kind, r.err
}

// Attribute is one fact about a file's sound: its code and its value.
type Attribute struct {
	Code  uint32
	Value uint32
}

// The codes of a file's attributes.
const (
	AttrBitRate    = 0 // kbps
	AttrLength     = 1 // seconds
	AttrVBR        = 2 // 0 or 1
	AttrSampleRate = 4 // Hz
	AttrBitDepth   = 5 // bits
)

// File is a file in an answer to a search.
type File struct {
	Name       string
	Size       uint64
	Extension  string
	Attributes []Attribute
}

// SearchResponse is what a peer answers to a search.
type SearchResponse struct {
	Username     string
	Token        uint32
	Files        []File
	FreeSlot     bool
	AverageSpeed uint32
	Queue        uint32
	// Locked are files the user lists and does not let anyone have: they show in a search and cannot be fetched.
	Locked []File
}

// Marshal makes the message: its code, then the rest compressed.
func (s SearchResponse) Marshal() ([]byte, error) {
	if len(s.Files) > MaxFiles {
		return nil, ErrLarge
	}
	var body writer
	body.str(s.Username)
	body.u32(s.Token)
	if err := writeFiles(&body, s.Files); err != nil {
		return nil, err
	}
	body.bool(s.FreeSlot)
	body.u32(s.AverageSpeed)
	body.u32(s.Queue)
	body.u32(0) // unknown, always 0
	if len(s.Locked) > MaxFiles {
		return nil, ErrLarge
	}
	if err := writeFiles(&body, s.Locked); err != nil {
		return nil, err
	}
	var out writer
	out.u32(CodeSearchResponse)
	zw := zlib.NewWriter(&out)
	if _, err := zw.Write(body.Bytes()); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return Pack(out.Bytes()), nil
}

// maxInflated is the most an answer may grow to when it is decompressed.
const maxInflated = 16 << 20

// ParseSearchResponse reads an answer from a message without its length.
func ParseSearchResponse(payload []byte) (SearchResponse, error) {
	if len(payload) < 4 {
		return SearchResponse{}, ErrShort
	}
	if code := binary.LittleEndian.Uint32(payload); code != CodeSearchResponse {
		return SearchResponse{}, codeError(CodeSearchResponse, code)
	}
	zr, err := zlib.NewReader(bytes.NewReader(payload[4:]))
	if err != nil {
		return SearchResponse{}, fmt.Errorf("proto: the answer is not compressed: %w", err)
	}
	defer zr.Close()
	r := &reader{r: io.LimitReader(zr, maxInflated)}
	var s SearchResponse
	s.Username = r.str()
	s.Token = r.u32()
	var err2 error
	if s.Files, err2 = readFiles(r); err2 != nil {
		return SearchResponse{}, err2
	}
	s.FreeSlot = r.bool()
	s.AverageSpeed = r.u32()
	s.Queue = r.u32()
	if r.err != nil {
		return SearchResponse{}, r.err
	}
	// the locked files come after, and many clients send none and end here: that is not an error
	r.u32()
	if r.err == nil {
		if locked, err := readFiles(r); err == nil {
			s.Locked = locked
		} else if errors.Is(err, ErrLarge) {
			return SearchResponse{}, err
		}
	}
	return s, nil
}

// writeFiles writes the number of files and then each.
func writeFiles(w *writer, files []File) error {
	if len(files) > MaxFiles {
		return ErrLarge
	}
	w.u32(uint32(len(files)))
	for _, f := range files {
		if len(f.Attributes) > MaxAttributes {
			return ErrLarge
		}
		w.u8(1)
		w.str(f.Name)
		w.u64(f.Size)
		w.str(f.Extension)
		w.u32(uint32(len(f.Attributes)))
		for _, a := range f.Attributes {
			w.u32(a.Code)
			w.u32(a.Value)
		}
	}
	return nil
}

// readFiles reads the number of files and then each, with each length bounded.
func readFiles(r *reader) ([]File, error) {
	n := r.u32()
	if r.err == nil && n > MaxFiles {
		return nil, ErrLarge
	}
	var out []File
	for i := uint32(0); i < n && r.err == nil; i++ {
		r.u8()
		f := File{Name: r.str(), Size: r.u64(), Extension: r.str()}
		na := r.u32()
		if r.err == nil && na > MaxAttributes {
			return nil, ErrLarge
		}
		for j := uint32(0); j < na && r.err == nil; j++ {
			f.Attributes = append(f.Attributes, Attribute{Code: r.u32(), Value: r.u32()})
		}
		out = append(out, f)
	}
	return out, r.err
}
