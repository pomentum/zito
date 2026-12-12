//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly || windows)

package src

import (
	"net"
	"syscall"
)

// multicastFrom does nothing on this system: the socket is bound to the adapter's address, which is as much as the standard library can ask.
func multicastFrom(net.IP) func(network, address string, c syscall.RawConn) error { return nil }
