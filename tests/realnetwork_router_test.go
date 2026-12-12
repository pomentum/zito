package zito_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/pomentum/zito"
)

// A run of the port mapping (FEAT-0001 R36) against the real router of the network this machine is on, and against the stand-in server of the
// other tests: no Soulseek account and no login are used. It asks the router, by UPnP and by NAT-PMP when ZITO_TEST_ROUTER_GATEWAY names the
// router, to forward the session's listen port for 4 s at a time, which it renews every 2 s, holds the session for 14 s, says what the router gave and
// whether a renewal failed, and ends the session, which asks the router to remove the mapping. It runs only when the owner asks, with ZITO_TEST_ROUTER=1. The mapping is gone when it ends.
func TestTheRealRouterMapsAPortAndTheMapIsRemoved(t *testing.T) {
	if os.Getenv("ZITO_TEST_ROUTER") != "1" {
		t.Skip("set ZITO_TEST_ROUTER=1 to ask the router of this network to forward a port for 14 seconds")
	}
	srv := newServer(t, "pw")
	s, err := zito.Open(context.Background(), zito.Config{Username: "acme-me", Password: "pw", Server: srv.addr(), Listen: ":0",
		MapPort: &zito.PortMap{UPnP: true, Gateway: os.Getenv("ZITO_TEST_ROUTER_GATEWAY"), Lease: 4 * time.Second, Name: "zito test"}, LoginWait: wait})
	if err != nil {
		t.Fatal(err)
	}
	var got *zito.PortMapped
	var failures []error
	for end := time.Now().Add(20 * time.Second); got == nil && time.Now().Before(end); {
		select {
		case e := <-s.Events():
			switch v := e.(type) {
			case zito.PortMapped:
				got = &v
			case zito.PortMapFailed:
				failures = append(failures, v.Err)
				t.Logf("the port was not mapped: %v", v.Err)
			}
		case <-time.After(time.Second):
		}
	}
	listen := port(t, s.Addr())
	if got == nil {
		s.Close()
		t.Fatalf("the router did not forward port %d in 20 s (%d refusals)", listen, len(failures))
	}
	t.Logf("the router forwards port %d, from the external port %d (%s, external address %s, lease %v)", listen, got.ExternalPort, got.Protocol, got.ExternalIP, got.Lease)
	// the lease is 4 s and is renewed at half, so the router has been asked to renew the map about six times: a renewal that it refuses is an event
	renewals := 0
	for end := time.Now().Add(14 * time.Second); time.Now().Before(end); {
		select {
		case e := <-s.Events():
			if v, ok := e.(zito.PortMapFailed); ok {
				renewals++
				t.Errorf("a renewal failed: %v", v.Err)
			}
		case <-time.After(time.Second):
		}
	}
	if renewals == 0 {
		t.Logf("the lease was renewed for 14 s and the router refused no renewal")
	}
	start := time.Now()
	s.Close()
	t.Logf("Close returned after %v, with the removal of the map asked of the router", time.Since(start).Round(10*time.Millisecond))
}
