//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package src

import (
	"net"
	"syscall"
)

// multicastFrom makes a socket send its multicast packets out of the adapter that has the address, and not out of the one the routing table
// would pick, which on a machine with several adapters (a virtual switch, a VPN) may not be the one the router is on.
func multicastFrom(ip net.IP) func(network, address string, c syscall.RawConn) error {
	return func(_, _ string, c syscall.RawConn) error {
		var a [4]byte
		copy(a[:], ip.To4())
		var serr error
		if err := c.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInet4Addr(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_IF, a)
		}); err != nil {
			return err
		}
		return serr
	}
}
