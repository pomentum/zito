// Package proto is the Soulseek protocol as zito speaks it: the framing of a message and the messages themselves (ADR-0003). Programs import this package: the code is in src/proto.
//
// It imports only the standard library. It opens no connection and no file.
// What it reads comes from strangers, so every length it reads is bounded before anything is allocated, and a message that is cut short, too
// long or too large is an error, never a panic.
//
// A message is a length of four bytes, then a code, then its fields. Integers are little-endian. A string is its length in four bytes, then its
// bytes. The code of a server message and of a peer message is four bytes; the code of the first message between peers (PeerInit and
// PierceFirewall) is one byte. The answer to a search is compressed with zlib after its code.
package proto
