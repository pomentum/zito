package src

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pomentum/zito/src/proto"
)

// PortMap asks the router to forward the listen port to this client, so that peers outside the home network can connect (ADR-0005 part D).
// It is off unless Config.MapPort is set, and does nothing without Config.Listen.
//
// NAT-PMP (RFC 6886) is tried when Gateway is set: the library cannot read the default gateway from the system with the standard library, so
// the program gives it. UPnP is tried after it, or alone, when UPnP is true: the router is found by a multicast search.
type PortMap struct {
	// Gateway is the router's address for NAT-PMP, a host or a host:port (port 5351 when none). Empty skips NAT-PMP.
	Gateway string
	// UPnP turns on the UPnP search. SSDP is the address it sends the search to, 239.255.255.250:1900 when empty.
	UPnP bool
	SSDP string
	// Lease is how long a mapping lasts before it is renewed, 2 hours when 0 and 2 seconds at the least. It is renewed at half.
	Lease time.Duration
	// Name is what a UPnP router lists the mapping as, "zito" when empty.
	Name string
}

// PortMapped is an event: the router forwards a port to this client.
type PortMapped struct {
	Protocol     string // "NAT-PMP" or "UPnP"
	ExternalIP   string
	ExternalPort int
	Lease        time.Duration // 0 when the router keeps it with no end
}

// PortMapFailed is an event: no router forwarded the port, or a renewal failed. The library asks again.
type PortMapFailed struct{ Err error }

const (
	natpmpTries   = 4 // tries of 250 ms doubling: 3.75 s, not the 9 of the RFC, since a router with no NAT-PMP is the usual case
	soapLimit     = 64 << 10
	descLimit     = 256 << 10
	mapRetryAfter = 10 * time.Second
	removeWait    = 3 * time.Second
)

type mapping interface {
	protocol() string
	// refresh adds the mapping or renews it, and says what the router gave.
	refresh(ctx context.Context) (ext int, ip string, lease time.Duration, err error)
	remove(ctx context.Context)
}

// mapPort holds a mapping of the listen port while the session lasts, and removes it when the session ends.
func (s *Session) mapPort(port int) {
	defer close(s.mapDone)
	m := s.cfg.MapPort
	secs := uint32(max(m.Lease, 2*time.Second) / time.Second)
	if m.Lease <= 0 {
		secs = 7200
	}
	var cands []mapping
	if m.Gateway != "" {
		gw := m.Gateway
		if _, _, err := net.SplitHostPort(gw); err != nil {
			gw = net.JoinHostPort(gw, "5351")
		}
		cands = append(cands, &natpmp{gw: gw, port: port, secs: secs})
	}
	if m.UPnP {
		ssdp := m.SSDP
		if ssdp == "" {
			ssdp = "239.255.255.250:1900"
		}
		name := m.Name
		if name == "" {
			name = "zito"
		}
		cands = append(cands, &upnp{ssdp: ssdp, port: port, secs: secs, name: name})
	}
	var cur mapping
	wait := time.Duration(0)
	for {
		select {
		case <-time.After(wait):
		case <-s.ctx.Done():
			if cur != nil {
				ctx, cancel := context.WithTimeout(context.Background(), removeWait)
				cur.remove(ctx)
				cancel()
			}
			return
		}
		var errs []error
		var ext int
		var ip string
		var lease time.Duration
		ok := false
		try := cands
		if cur != nil {
			try = []mapping{cur}
		}
		for _, c := range try {
			var err error
			if ext, ip, lease, err = c.refresh(s.ctx); err == nil {
				if cur != c {
					cur = c
					s.push(PortMapped{Protocol: c.protocol(), ExternalIP: ip, ExternalPort: ext, Lease: lease})
					if ext != port {
						_ = s.write(proto.SetListenPort(uint32(ext))) // the port peers must use is the router's, not ours
					}
				}
				ok = true
				break
			} else {
				errs = append(errs, fmt.Errorf("%s: %w", c.protocol(), err))
			}
		}
		if !ok {
			if s.ctx.Err() != nil {
				continue
			}
			s.push(PortMapFailed{Err: errors.Join(errs...)})
			wait = mapRetryAfter
			continue
		}
		wait = lease / 2
		if lease == 0 {
			wait = time.Hour
		}
		wait = max(wait, time.Second)
	}
}

// ---- NAT-PMP, RFC 6886 [V-web, read 2026-12-12]

type natpmp struct {
	gw   string
	port int
	secs uint32
	ext  uint16 // what the router gave last, asked for again on a renewal
}

func (n *natpmp) protocol() string { return "NAT-PMP" }

// exchange sends a request and waits for its answer, again after 250 ms, then 500 ms, and so on. An answer from another address cannot reach
// a connected socket, so it is dropped by the system, as the RFC asks.
func (n *natpmp) exchange(ctx context.Context, req []byte, wantOp byte, size int) ([]byte, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp", n.gw)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	wait := 250 * time.Millisecond
	buf := make([]byte, 64)
	for i := 0; i < natpmpTries; i++ {
		if _, err := conn.Write(req); err != nil {
			return nil, err
		}
		_ = conn.SetReadDeadline(time.Now().Add(wait))
		for {
			k, err := conn.Read(buf)
			if err != nil {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					break // no answer in time: ask again
				}
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				return nil, err // the gateway said the port is closed, or the socket failed: there is no NAT-PMP there
			}
			if k == size && buf[0] == 0 && buf[1] == wantOp {
				if code := binary.BigEndian.Uint16(buf[2:4]); code != 0 {
					return nil, fmt.Errorf("the gateway refused with result %d", code)
				}
				return append([]byte(nil), buf[:k]...), nil
			}
			// anything else is not the answer to this request: read on until the wait ends
		}
		wait *= 2
	}
	return nil, errors.New("the gateway did not answer")
}

func (n *natpmp) mapRequest(ext uint16, secs uint32) []byte {
	b := make([]byte, 12)
	b[1] = 2 // TCP
	binary.BigEndian.PutUint16(b[4:], uint16(n.port))
	binary.BigEndian.PutUint16(b[6:], ext)
	binary.BigEndian.PutUint32(b[8:], secs)
	return b
}

func (n *natpmp) refresh(ctx context.Context) (int, string, time.Duration, error) {
	ipResp, err := n.exchange(ctx, []byte{0, 0}, 128, 12)
	if err != nil {
		return 0, "", 0, err
	}
	ip := net.IP(ipResp[8:12]).String() // the address is in natural order
	ask := n.ext
	if ask == 0 {
		ask = uint16(n.port)
	}
	r, err := n.exchange(ctx, n.mapRequest(ask, n.secs), 130, 16)
	if err != nil {
		return 0, "", 0, err
	}
	if int(binary.BigEndian.Uint16(r[8:10])) != n.port {
		return 0, "", 0, errors.New("the gateway mapped another internal port")
	}
	n.ext = binary.BigEndian.Uint16(r[10:12])
	return int(n.ext), ip, time.Duration(binary.BigEndian.Uint32(r[12:16])) * time.Second, nil
}

func (n *natpmp) remove(ctx context.Context) {
	_, _ = n.exchange(ctx, n.mapRequest(0, 0), 130, 16)
}

// ---- UPnP Internet Gateway Device [V-web, read 2026-12-12: the source of open-source UPnP clients, for the search, the walk and the envelope]

type upnp struct {
	ssdp    string
	port    int
	secs    uint32
	name    string
	control string // the router's control URL, once found
	urn     string // the service type of the control URL
	local   string // this machine's address, as the router sees it
	ext     int
	forever bool // the router takes no lease: the mapping is asked with 0
}

func (u *upnp) protocol() string { return "UPnP" }

type upnpService struct {
	Type    string `xml:"serviceType"`
	Control string `xml:"controlURL"`
}
type upnpDevice struct {
	Services []upnpService `xml:"serviceList>service"`
	Devices  []upnpDevice  `xml:"deviceList>device"`
}

func (d upnpDevice) find() (upnpService, bool) {
	for _, s := range d.Services {
		if strings.HasPrefix(s.Type, "urn:schemas-upnp-org:service:WANIPConnection:") || strings.HasPrefix(s.Type, "urn:schemas-upnp-org:service:WANPPPConnection:") {
			return s, true
		}
	}
	for _, c := range d.Devices {
		if s, ok := c.find(); ok {
			return s, true
		}
	}
	return upnpService{}, false
}

// discover finds the router's control URL. It trusts an address only if it is the one that answered the search: a description or a control
// URL on any other host is refused, so a reply on the local network cannot send this client to fetch from elsewhere.
// lanAddrs are the IPv4 addresses of this machine that a router can be reached from: one for each address of each adapter that is up, takes
// multicast and is not a loopback, and none that the system made for itself when it found no network (169.254.0.0/16).
func lanAddrs() []net.IP {
	var out []net.IP
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for _, ifi := range ifs {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 || ifi.Flags&net.FlagMulticast == 0 {
			continue
		}
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				if ip := n.IP.To4(); ip != nil && !ip.IsLinkLocalUnicast() {
					out = append(out, ip)
				}
			}
		}
	}
	return out
}

// searchSockets opens the sockets a search leaves from. A search for a router goes out of every adapter of this machine, since a machine with
// several (a virtual switch, a VPN) sends one out of the adapter its routing table prefers, and the router may not be on that one. A search to
// an address that is not a multicast one, as a test makes, leaves from the one socket the system picks: a socket bound to an adapter's
// address may not reach a loopback address, and a router that is asked by its address needs no choice of adapter.
func searchSockets(dst *net.UDPAddr) ([]net.PacketConn, error) {
	var out []net.PacketConn
	if dst.IP.IsMulticast() {
		for _, ip := range lanAddrs() {
			lc := net.ListenConfig{Control: multicastFrom(ip)}
			if pc, err := lc.ListenPacket(context.Background(), "udp4", net.JoinHostPort(ip.String(), "0")); err == nil {
				out = append(out, pc)
			}
		}
	}
	if len(out) == 0 {
		pc, err := net.ListenPacket("udp4", "0.0.0.0:0")
		if err != nil {
			return nil, err
		}
		out = append(out, pc)
	}
	return out, nil
}

type ssdpAnswer struct {
	data []byte
	from net.Addr
}

func (u *upnp) discover(ctx context.Context) error {
	dst, err := net.ResolveUDPAddr("udp4", u.ssdp)
	if err != nil {
		return err
	}
	pcs, err := searchSockets(dst)
	if err != nil {
		return err
	}
	defer func() {
		for _, pc := range pcs {
			pc.Close()
		}
	}()
	stop := context.AfterFunc(ctx, func() {
		for _, pc := range pcs {
			pc.Close()
		}
	})
	defer stop()
	sent := 0
	for _, pc := range pcs {
		ok := false
		for _, st := range []string{"urn:schemas-upnp-org:device:InternetGatewayDevice:2", "urn:schemas-upnp-org:device:InternetGatewayDevice:1"} {
			req := "M-SEARCH * HTTP/1.1\r\nHOST: " + u.ssdp + "\r\nST: " + st + "\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nUSER-AGENT: zito\r\n\r\n"
			if _, err := pc.WriteTo([]byte(req), dst); err == nil {
				ok = true
			}
		}
		if ok {
			sent++
		}
	}
	if sent == 0 {
		return errors.New("the search could not be sent from any adapter")
	}
	answers := make(chan ssdpAnswer)
	var readers sync.WaitGroup
	for _, pc := range pcs {
		readers.Add(1)
		go func() {
			defer readers.Done()
			_ = pc.SetReadDeadline(time.Now().Add(3 * time.Second))
			buf := make([]byte, 4096)
			for {
				n, from, err := pc.ReadFrom(buf)
				if err != nil {
					return
				}
				select {
				case answers <- ssdpAnswer{append([]byte(nil), buf[:n]...), from}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() { readers.Wait(); close(answers) }()
	for a := range answers {
		resp, err := readHead(bufio.NewReader(bytes.NewReader(a.data)))
		if err != nil || resp.Status != 200 {
			continue
		}
		loc, err := url.Parse(resp.Header["location"])
		if err != nil || loc.Scheme != "http" || loc.Hostname() != a.from.(*net.UDPAddr).IP.String() {
			continue
		}
		if err := u.read(ctx, loc); err == nil {
			return nil
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errors.New("no router answered the search")
}

func (u *upnp) read(ctx context.Context, loc *url.URL) error {
	resp, err := lanDo(ctx, "GET", loc.String(), nil, nil, descLimit)
	if err != nil {
		return err
	}
	var root struct {
		Device upnpDevice `xml:"device"`
	}
	if err := xml.NewDecoder(bytes.NewReader(resp.Body)).Decode(&root); err != nil {
		return err
	}
	svc, ok := root.Device.find()
	if !ok {
		return errors.New("the router has no WAN connection service")
	}
	ctl, err := loc.Parse(svc.Control)
	if err != nil || ctl.Hostname() != loc.Hostname() || ctl.Scheme != "http" {
		return errors.New("the router's control URL is not on the router")
	}
	c, err := net.Dial("udp", loc.Host) // no packet is sent: it says which of this machine's addresses reaches the router
	if err != nil {
		return err
	}
	u.local = c.LocalAddr().(*net.UDPAddr).IP.String()
	c.Close()
	u.control, u.urn = ctl.String(), svc.Type
	return nil
}

type upnpError struct{ Code int }

func (e upnpError) Error() string {
	return "the router refused with UPnP error " + strconv.Itoa(e.Code)
}

// soap calls an action of the control URL and gives the text of each element of the answer by name.
func (u *upnp) soap(ctx context.Context, action string, args ...[2]string) (map[string]string, error) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" ?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>`)
	fmt.Fprintf(&b, `<u:%s xmlns:u="%s">`, action, u.urn)
	for _, a := range args {
		b.WriteString("<" + a[0] + ">")
		_ = xml.EscapeText(&b, []byte(a[1]))
		b.WriteString("</" + a[0] + ">")
	}
	fmt.Fprintf(&b, `</u:%s></s:Body></s:Envelope>`, action)
	// SOAPAction is spelled this way on purpose: some routers are particular
	resp, err := lanDo(ctx, "POST", u.control, map[string]string{"Content-Type": `text/xml; charset="utf-8"`, "SOAPAction": `"` + u.urn + "#" + action + `"`}, []byte(b.String()), soapLimit)
	if err != nil {
		return nil, err
	}
	body := resp.Body
	leaves := map[string]string{}
	dec := xml.NewDecoder(bytes.NewReader(body))
	var name string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name = t.Name.Local
		case xml.CharData:
			if v := strings.TrimSpace(string(t)); v != "" && name != "" {
				leaves[name] = v
			}
		case xml.EndElement:
			name = ""
		}
	}
	if resp.Status >= 400 {
		code, _ := strconv.Atoi(leaves["errorCode"])
		return nil, upnpError{Code: code}
	}
	return leaves, nil
}

func (u *upnp) refresh(ctx context.Context) (int, string, time.Duration, error) {
	if u.control == "" {
		if err := u.discover(ctx); err != nil {
			return 0, "", 0, err
		}
	}
	ipv, err := u.soap(ctx, "GetExternalIPAddress")
	if err != nil {
		u.control = "" // look for the router again next time
		return 0, "", 0, err
	}
	add := func() error {
		lease := strconv.Itoa(int(u.secs))
		if u.forever {
			lease = "0"
		}
		p := strconv.Itoa(u.port)
		_, err := u.soap(ctx, "AddPortMapping", [2]string{"NewRemoteHost", ""}, [2]string{"NewExternalPort", p}, [2]string{"NewProtocol", "TCP"},
			[2]string{"NewInternalPort", p}, [2]string{"NewInternalClient", u.local}, [2]string{"NewEnabled", "1"},
			[2]string{"NewPortMappingDescription", u.name}, [2]string{"NewLeaseDuration", lease})
		return err
	}
	err = add()
	var ue upnpError
	if errors.As(err, &ue) && ue.Code == 725 && !u.forever { // OnlyPermanentLeasesSupported [Inf: the code is from the IGD error table, which was not read]
		u.forever = true
		err = add()
	}
	if err != nil {
		return 0, "", 0, err
	}
	u.ext = u.port
	if u.forever {
		return u.ext, ipv["NewExternalIPAddress"], 0, nil
	}
	return u.ext, ipv["NewExternalIPAddress"], time.Duration(u.secs) * time.Second, nil
}

func (u *upnp) remove(ctx context.Context) {
	if u.control == "" {
		return
	}
	_, _ = u.soap(ctx, "DeletePortMapping", [2]string{"NewRemoteHost", ""}, [2]string{"NewExternalPort", strconv.Itoa(u.ext)}, [2]string{"NewProtocol", "TCP"})
}
