package zito_test

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/proto"
)

// routerNATPMP stands in for a router that speaks NAT-PMP, on this machine only. It gives the port one above the one asked, and a lease of 2 s.
type routerNATPMP struct {
	conn   *net.UDPConn
	maps   chan [3]uint32 // internal port, suggested external port, lifetime of each map request
	result uint16         // what it answers with, 0 for success
}

func newRouterNATPMP(t *testing.T, result uint16) *routerNATPMP {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	r := &routerNATPMP{conn: c, maps: make(chan [3]uint32, 32), result: result}
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, 64)
		for {
			n, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			switch {
			case n == 2 && buf[0] == 0 && buf[1] == 0:
				out := make([]byte, 12)
				out[1] = 128
				binary.BigEndian.PutUint16(out[2:], r.result)
				copy(out[8:], net.IPv4(203, 0, 113, 9).To4())
				c.WriteToUDP(out, from)
			case n == 12 && buf[0] == 0 && buf[1] == 2:
				internal, suggested, life := binary.BigEndian.Uint16(buf[4:]), binary.BigEndian.Uint16(buf[6:]), binary.BigEndian.Uint32(buf[8:])
				r.maps <- [3]uint32{uint32(internal), uint32(suggested), life}
				out := make([]byte, 16)
				out[1] = 130
				binary.BigEndian.PutUint16(out[2:], r.result)
				binary.BigEndian.PutUint16(out[8:], internal)
				if life > 0 {
					binary.BigEndian.PutUint16(out[10:], internal+1) // not the one asked for
					binary.BigEndian.PutUint32(out[12:], min(life, 2))
				}
				c.WriteToUDP(out, from)
			}
		}
	}()
	return r
}

func nextMap(t *testing.T, ch chan [3]uint32) [3]uint32 {
	t.Helper()
	select {
	case m := <-ch:
		return m
	case <-time.After(wait):
		t.Fatal("the router was sent no map request")
		return [3]uint32{}
	}
}

func openMapped(t *testing.T, pm *zito.PortMap) (*zito.Session, *fakeServer) {
	t.Helper()
	srv := newServer(t, "pw")
	s, err := zito.Open(context.Background(), zito.Config{Username: "acme-me", Password: "pw", Server: srv.addr(), Listen: "127.0.0.1:0", MapPort: pm, LoginWait: wait})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, srv
}

func nextMapped(t *testing.T, s *zito.Session) zito.PortMapped {
	t.Helper()
	deadline := time.After(wait)
	for {
		select {
		case e := <-s.Events():
			switch v := e.(type) {
			case zito.PortMapped:
				return v
			case zito.PortMapFailed:
				t.Fatalf("the port was not mapped: %v", v.Err)
			}
		case <-deadline:
			t.Fatal("no event told the port was mapped")
		}
	}
}

// FEAT-0001 R36: NAT-PMP maps the listen port, the server is told the port the router gave, the lease is renewed at half and the map is removed on close.
func TestNATPMPMapsTheListenPortRenewsItAndRemovesItOnClose(t *testing.T) {
	router := newRouterNATPMP(t, 0)
	s, srv := openMapped(t, &zito.PortMap{Gateway: router.conn.LocalAddr().String(), Lease: 2 * time.Second})
	listen := uint32(port(t, s.Addr()))
	m := nextMap(t, router.maps)
	if m[0] != listen || m[1] != listen || m[2] != 2 {
		t.Fatalf("the first request was %v for port %d", m, listen)
	}
	ev := nextMapped(t, s)
	if ev.Protocol != "NAT-PMP" || ev.ExternalIP != "203.0.113.9" || ev.ExternalPort != int(listen)+1 || ev.Lease != 2*time.Second {
		t.Fatalf("%+v", ev)
	}
	// the server is told the port the router gave, not the one this client listens on
	for {
		m := srv.nextCode(t, proto.CodeSetListenPort)
		if binary.LittleEndian.Uint32(m[4:]) == listen+1 {
			break
		}
	}
	// a renewal comes by itself at half the lease, asking again for the port the router gave
	r := nextMap(t, router.maps)
	if r[0] != listen || r[1] != listen+1 || r[2] != 2 {
		t.Fatalf("the renewal was %v", r)
	}
	s.Close()
	// Close has waited for the removal: it is there already
	select {
	case d := <-router.maps:
		for d[2] != 0 { // a renewal that was already on its way
			d = nextMap(t, router.maps)
		}
		if d[0] != listen || d[1] != 0 {
			t.Errorf("the removal was %v", d)
		}
	default:
		t.Fatal("Close returned before the router was told to remove the map")
	}
}

// FEAT-0001 R36: a gateway that refuses is reported, and the session goes on.
func TestAGatewayThatRefusesTheMapIsReportedAndTheSessionGoesOn(t *testing.T) {
	router := newRouterNATPMP(t, 2)
	s, _ := openMapped(t, &zito.PortMap{Gateway: router.conn.LocalAddr().String()})
	deadline := time.After(wait)
	for {
		select {
		case e := <-s.Events():
			if f, ok := e.(zito.PortMapFailed); ok {
				if !strings.Contains(f.Err.Error(), "result 2") {
					t.Errorf("%v", f.Err)
				}
				select {
				case <-s.Done():
					t.Error("the session ended")
				default:
				}
				return
			}
		case <-deadline:
			t.Fatal("no failure was reported")
		}
	}
}

// routerUPnP stands in for a router with a UPnP gateway device: the search over UDP, the description and the control URL over HTTP.
type routerUPnP struct {
	ssdp    *net.UDPConn
	http    *httptest.Server
	mu      sync.Mutex
	calls   []string // each action with its arguments
	denyTTL bool     // refuse a lease with error 725
	offsite string   // a control URL on another host, when set
	chunked bool     // answers the actions in chunks, with no length
	huge    bool     // answers GetExternalIPAddress with more than the client takes
}

func newRouterUPnP(t *testing.T) *routerUPnP {
	t.Helper()
	r := &routerUPnP{}
	r.http = httptest.NewServer(http.HandlerFunc(r.serve))
	t.Cleanup(r.http.Close)
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	r.ssdp = c
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if strings.HasPrefix(string(buf[:n]), "M-SEARCH * HTTP/1.1\r\n") && strings.Contains(string(buf[:n]), "ssdp:discover") {
				c.WriteToUDP([]byte("HTTP/1.1 200 OK\r\nST: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\nUSN: uuid:demo\r\nLOCATION: "+r.http.URL+"/desc.xml\r\n\r\n"), from)
			}
		}
	}()
	return r
}

func (r *routerUPnP) serve(w http.ResponseWriter, q *http.Request) {
	if q.URL.Path == "/desc.xml" {
		ctl := "/ctl"
		if r.offsite != "" {
			ctl = r.offsite
		}
		fmt.Fprintf(w, `<root><device><deviceList><device><deviceType>urn:schemas-upnp-org:device:WANDevice:1</deviceType><deviceList><device><serviceList><service><serviceType>urn:schemas-upnp-org:service:WANIPConnection:1</serviceType><controlURL>%s</controlURL></service></serviceList></device></deviceList></device></deviceList></device></root>`, ctl)
		return
	}
	body, _ := io.ReadAll(q.Body)
	action := q.Header.Get("SOAPAction")
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.chunked {
		defer w.(http.Flusher).Flush() // a body that is flushed has no length: it goes in chunks
	}
	switch action {
	case `"urn:schemas-upnp-org:service:WANIPConnection:1#GetExternalIPAddress"`:
		r.calls = append(r.calls, "GetExternalIPAddress")
		if r.huge {
			fmt.Fprint(w, strings.Repeat(" ", 100<<10))
		}
		fmt.Fprint(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:GetExternalIPAddressResponse xmlns:u="urn:schemas-upnp-org:service:WANIPConnection:1"><NewExternalIPAddress>203.0.113.7</NewExternalIPAddress></u:GetExternalIPAddressResponse></s:Body></s:Envelope>`)
	case `"urn:schemas-upnp-org:service:WANIPConnection:1#AddPortMapping"`:
		b := string(body)
		r.calls = append(r.calls, "AddPortMapping "+between(b, "NewExternalPort")+" "+between(b, "NewProtocol")+" "+between(b, "NewInternalPort")+" "+between(b, "NewInternalClient")+" lease="+between(b, "NewLeaseDuration")+" "+between(b, "NewPortMappingDescription"))
		if r.denyTTL && between(b, "NewLeaseDuration") != "0" {
			w.WriteHeader(500)
			fmt.Fprint(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>725</errorCode><errorDescription>OnlyPermanentLeasesSupported</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`)
			return
		}
		fmt.Fprint(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:AddPortMappingResponse xmlns:u="urn:schemas-upnp-org:service:WANIPConnection:1"/></s:Body></s:Envelope>`)
	case `"urn:schemas-upnp-org:service:WANIPConnection:1#DeletePortMapping"`:
		b := string(body)
		r.calls = append(r.calls, "DeletePortMapping "+between(b, "NewExternalPort")+" "+between(b, "NewProtocol"))
		fmt.Fprint(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:DeletePortMappingResponse xmlns:u="urn:schemas-upnp-org:service:WANIPConnection:1"/></s:Body></s:Envelope>`)
	default:
		w.WriteHeader(500)
	}
}

func between(s, tag string) string {
	i := strings.Index(s, "<"+tag+">")
	if i < 0 {
		return ""
	}
	i += len(tag) + 2
	return s[i : i+strings.Index(s[i:], "</")]
}

func (r *routerUPnP) seen() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

// FEAT-0001 R36: UPnP finds the router by the search, reads its description, maps the port with the lease and removes it on close.
func TestUPnPFindsTheRouterMapsTheListenPortAndRemovesItOnClose(t *testing.T) {
	router := newRouterUPnP(t)
	s, _ := openMapped(t, &zito.PortMap{UPnP: true, SSDP: router.ssdp.LocalAddr().String(), Lease: 20 * time.Second, Name: "zito-demo"})
	listen := port(t, s.Addr())
	ev := nextMapped(t, s)
	if ev.Protocol != "UPnP" || ev.ExternalIP != "203.0.113.7" || ev.ExternalPort != listen || ev.Lease != 20*time.Second {
		t.Fatalf("%+v", ev)
	}
	want := fmt.Sprintf("AddPortMapping %d TCP %d 127.0.0.1 lease=20 zito-demo", listen, listen)
	if got := router.seen(); len(got) != 2 || got[0] != "GetExternalIPAddress" || got[1] != want {
		t.Fatalf("%q, want the second to be %q", got, want)
	}
	s.Close()
	got := router.seen()
	if last := got[len(got)-1]; last != fmt.Sprintf("DeletePortMapping %d TCP", listen) {
		t.Errorf("after Close the last call was %q", last)
	}
}

// FEAT-0001 R36: a router that takes no lease is asked again with none.
func TestARouterThatTakesNoLeaseIsAskedAgainWithNone(t *testing.T) {
	router := newRouterUPnP(t)
	router.denyTTL = true
	s, _ := openMapped(t, &zito.PortMap{UPnP: true, SSDP: router.ssdp.LocalAddr().String(), Lease: 20 * time.Second})
	ev := nextMapped(t, s)
	if ev.Lease != 0 {
		t.Errorf("a mapping with no end had a lease of %v", ev.Lease)
	}
	got := router.seen()
	if len(got) != 3 || !strings.Contains(got[1], "lease=20") || !strings.Contains(got[2], "lease=0") {
		t.Fatalf("%q", got)
	}
}

// FEAT-0001 R36: a description that sends this client to another host is refused: nothing is asked of that host and nothing is mapped.
func TestAControlURLOnAnotherHostThanTheRouterIsRefused(t *testing.T) {
	router := newRouterUPnP(t)
	router.offsite = "http://" + net.JoinHostPort("192.0.2.1", strconv.Itoa(80)) + "/ctl"
	s, _ := openMapped(t, &zito.PortMap{UPnP: true, SSDP: router.ssdp.LocalAddr().String()})
	deadline := time.After(wait)
	for {
		select {
		case e := <-s.Events():
			switch e.(type) {
			case zito.PortMapped:
				t.Fatal("a port was mapped through a control URL on another host")
			case zito.PortMapFailed:
				if len(router.seen()) != 0 {
					t.Errorf("the router was asked %q", router.seen())
				}
				return
			}
		case <-deadline:
			t.Fatal("no failure was reported")
		}
	}
}

// FEAT-0001 R36: an answer in chunks is read, and an answer longer than the client takes is refused.
func TestAnAnswerInChunksIsReadAndAnAnswerThatIsTooLongIsRefused(t *testing.T) {
	router := newRouterUPnP(t)
	router.chunked = true
	s, _ := openMapped(t, &zito.PortMap{UPnP: true, SSDP: router.ssdp.LocalAddr().String()})
	if ev := nextMapped(t, s); ev.ExternalIP != "203.0.113.7" {
		t.Fatalf("%+v", ev)
	}
	big := newRouterUPnP(t)
	big.huge = true
	s2, _ := openMapped(t, &zito.PortMap{UPnP: true, SSDP: big.ssdp.LocalAddr().String()})
	deadline := time.After(wait)
	for {
		select {
		case e := <-s2.Events():
			switch e.(type) {
			case zito.PortMapped:
				t.Fatal("an answer of 100 KB was taken")
			case zito.PortMapFailed:
				return
			}
		case <-deadline:
			t.Fatal("no failure was reported")
		}
	}
}

// lanAdapters are the adapters of this machine that are up, take multicast, are not loopbacks and have an IPv4 address that is not
// link-local, with those addresses: the adapters a search for a router must leave from.
func lanAdapters(t *testing.T) (ifs []net.Interface, addrs []string) {
	t.Helper()
	all, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, ifi := range all {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 || ifi.Flags&net.FlagMulticast == 0 {
			continue
		}
		as, _ := ifi.Addrs()
		found := false
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok {
				if ip := n.IP.To4(); ip != nil && !ip.IsLinkLocalUnicast() {
					addrs = append(addrs, ip.String())
					found = true
				}
			}
		}
		if found {
			ifs = append(ifs, ifi)
		}
	}
	return ifs, addrs
}

// FEAT-0001 R36, BUG-0003: the search for a router leaves from every adapter of the machine, since a machine with several sends a search
// out of the one its routing table prefers, and the router may not be on that one. The stand-in listens on a multicast group of its own, on
// every adapter, and notes the socket (address and port) each search came from: a search from each adapter is a socket of its own, so there
// are as many as there are addresses, and one search from one socket is one. A machine with one address has nothing to show, and so has a
// machine that does not loop a multicast packet back to a listener on the same host (a firewall can stop it): the test is skipped on both.
func TestTheSearchForARouterLeavesFromEveryAdapter(t *testing.T) {
	ifs, addrs := lanAdapters(t)
	if len(addrs) < 2 {
		t.Skip("this machine has one address that a router can be reached from: a search from every adapter is the same as a search from one")
	}
	free, err := net.ListenPacket("udp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	_, p, _ := net.SplitHostPort(free.LocalAddr().String())
	free.Close()
	group := "239.255.255.250:" + p
	gaddr, err := net.ResolveUDPAddr("udp4", group)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	from := map[string]bool{}
	for i := range ifs {
		pc, err := net.ListenMulticastUDP("udp4", &ifs[i], gaddr)
		if err != nil {
			t.Skipf("the stand-in cannot join the multicast group on %s: %v", ifs[i].Name, err)
		}
		defer pc.Close()
		go func() {
			buf := make([]byte, 2048)
			for {
				n, a, err := pc.ReadFrom(buf)
				if err != nil {
					return
				}
				if strings.HasPrefix(string(buf[:n]), "M-SEARCH") {
					mu.Lock()
					from[a.String()] = true
					mu.Unlock()
				}
			}
		}()
	}
	// a control: a packet from a plain socket must reach the stand-in, or this machine does not loop multicast back and nothing can be shown
	probe, err := net.ListenPacket("udp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	probe.WriteTo([]byte("M-SEARCH probe"), gaddr)
	probe.Close()
	time.Sleep(time.Second)
	mu.Lock()
	heard := len(from)
	from = map[string]bool{}
	mu.Unlock()
	if heard == 0 {
		t.Skip("this machine does not loop a multicast packet back to a listener on it, so the stand-in cannot hear a search")
	}
	srv := newServer(t, "pw")
	s, err := zito.Open(context.Background(), zito.Config{Username: "acme-me", Password: "pw", Server: srv.addr(), Listen: "127.0.0.1:0",
		MapPort: &zito.PortMap{UPnP: true, SSDP: group, Lease: 20 * time.Second}, LoginWait: wait})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		mu.Lock()
		n := len(from)
		mu.Unlock()
		if n >= len(addrs) {
			break
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(from) < len(addrs) {
		t.Errorf("the searches came from %d sockets %v, and the machine has %d addresses %v", len(from), from, len(addrs), addrs)
	}
}
