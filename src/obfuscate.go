package src

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"

	"github.com/pomentum/zito/src/proto"
)

// obfConn is a connection that obfuscates what is written and gives back what is read plain. Each message has a key of its own, so a write
// is one whole message, and a read never goes past the end of a message: it holds only the bytes of the message that it has read, so
// that Plain can switch it off after the first message of a connection that is not obfuscated after it.
type obfConn struct {
	net.Conn

	plain atomic.Bool

	rmu     sync.Mutex
	head    [8]byte // the key and the length of the message, which a read fills as the bytes come
	headN   int
	ks      *proto.Keystream
	body    uint32 // the bytes of the message still to read
	inBody  bool
	pending []byte // plain bytes read and not yet given

	wmu sync.Mutex
}

var (
	errMidMessage = errors.New("zito: a connection can only be made plain between messages")
	errNotWhole   = errors.New("zito: an obfuscated write holds one whole message")
)

func newObfConn(c net.Conn) *obfConn { return &obfConn{Conn: c} }

// Plain makes the connection pass bytes through, both ways. It is called after the first message of a connection that is plain after it,
// and fails if a message is half read.
func (c *obfConn) Plain() error {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	if c.inBody || c.headN != 0 || len(c.pending) > 0 {
		return errMidMessage
	}
	c.plain.Store(true)
	return nil
}

// Read gives plain bytes.
func (c *obfConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if c.plain.Load() {
		return c.Conn.Read(p)
	}
	c.rmu.Lock()
	defer c.rmu.Unlock()
	if len(c.pending) > 0 {
		n := copy(p, c.pending)
		c.pending = c.pending[n:]
		return n, nil
	}
	if !c.inBody {
		for c.headN < len(c.head) {
			n, err := c.Conn.Read(c.head[c.headN:])
			c.headN += n
			if err != nil && c.headN < len(c.head) {
				return 0, err
			}
		}
		var key [4]byte
		copy(key[:], c.head[:4])
		c.ks = proto.NewKeystream(key)
		var length [4]byte
		c.ks.XORKeyStream(length[:], c.head[4:])
		c.headN = 0
		n := binary.LittleEndian.Uint32(length[:])
		if n > proto.MaxFrame {
			return 0, proto.ErrLarge
		}
		c.inBody, c.body = n > 0, n
		c.pending = append(c.pending[:0], length[:]...)
		got := copy(p, c.pending)
		c.pending = c.pending[got:]
		return got, nil
	}
	want := min(uint32(len(p)), c.body)
	n, err := c.Conn.Read(p[:want])
	c.ks.XORKeyStream(p[:n], p[:n])
	c.body -= uint32(n)
	if c.body == 0 {
		c.inBody = false
	}
	return n, err
}

// Write obfuscates the message it is given, which is one whole message with its length, with a key of its own. Every write of the library is
// one message.
func (c *obfConn) Write(p []byte) (int, error) {
	if c.plain.Load() {
		return c.Conn.Write(p)
	}
	if len(p) < 4 || uint64(binary.LittleEndian.Uint32(p))+4 != uint64(len(p)) {
		return 0, errNotWhole
	}
	var key [4]byte
	if _, err := io.ReadFull(rand.Reader, key[:]); err != nil {
		return 0, err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if _, err := c.Conn.Write(proto.Obfuscate(key, p)); err != nil {
		return 0, err
	}
	return len(p), nil
}

// plainAfterInit makes a connection that is not of type P plain after its first message, if it is obfuscated. A plain connection is left.
func plainAfterInit(conn net.Conn, kind string) {
	if oc, ok := conn.(*obfConn); ok && kind != "P" {
		_ = oc.Plain()
	}
}
