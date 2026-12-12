package proto

import (
	"encoding/binary"
	"errors"
	"math/bits"
)

// ObfuscationRotated is the type of obfuscation that rotates a key, the one type the library speaks. 0 is none.
const ObfuscationRotated = 1

// Keystream is the keystream of one obfuscated message. The first 4 bytes of the message are its key. The key is a little-endian number, and
// each block of 4 bytes of what follows is XORed with the number rotated 31 bits right once more than the block before it, the first block with
// the key rotated once. A last block of fewer than 4 bytes uses the first bytes of its block of key.
type Keystream struct {
	key   uint32
	block [4]byte
	used  int
}

// NewKeystream starts the keystream of a message with the key it was sent with.
func NewKeystream(key [4]byte) *Keystream {
	return &Keystream{key: binary.LittleEndian.Uint32(key[:]), used: 4}
}

// XORKeyStream XORs src with the next bytes of the keystream into dst. dst and src may be the same slice. The same call turns plain bytes
// into obfuscated ones and back.
func (k *Keystream) XORKeyStream(dst, src []byte) {
	for i := range src {
		if k.used == 4 {
			k.key = bits.RotateLeft32(k.key, 1) // a rotation of 31 bits to the right
			binary.LittleEndian.PutUint32(k.block[:], k.key)
			k.used = 0
		}
		dst[i] = src[i] ^ k.block[k.used]
		k.used++
	}
}

// Obfuscate gives a message as it goes on the wire: the key, and then the message, with its length, XORed with the keystream of the key.
func Obfuscate(key [4]byte, message []byte) []byte {
	out := make([]byte, 4+len(message))
	copy(out, key[:])
	NewKeystream(key).XORKeyStream(out[4:], message)
	return out
}

// ErrObfuscated is a message too short to hold its key.
var ErrObfuscated = errors.New("proto: an obfuscated message is shorter than its key")

// Deobfuscate gives the message of one obfuscated message as it came on the wire, with its length.
func Deobfuscate(wire []byte) ([]byte, error) {
	if len(wire) < 4 {
		return nil, ErrObfuscated
	}
	var key [4]byte
	copy(key[:], wire)
	out := make([]byte, len(wire)-4)
	NewKeystream(key).XORKeyStream(out, wire[4:])
	return out, nil
}
