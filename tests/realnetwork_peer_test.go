package zito_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pomentum/zito"
	"github.com/pomentum/zito/proto"
	"github.com/pomentum/zito/share"
)

// sameMachine gives the Dial of the two sessions of this test, which run on one machine behind one router. A connection from one account to
// the other goes to the public address the server saw, which a router that does not loop back never gives back to this machine, so it is
// dialled at 127.0.0.1 instead, as a router that loops back would do. The public address comes from the login answer. The server and every
// other user are dialled as always, so the search, the server's messages and the distributed network are the real ones.
type sameMachine struct {
	mu     sync.Mutex
	public string
}

func (m *sameMachine) set(ip string) {
	m.mu.Lock()
	m.public = ip
	m.mu.Unlock()
}

func (m *sameMachine) dial(ctx context.Context, addr string) (net.Conn, error) {
	var d net.Dialer
	if host, port, err := net.SplitHostPort(addr); err == nil && (port == "2234" || port == "2235") {
		m.mu.Lock()
		same := m.public != "" && host == m.public
		m.mu.Unlock()
		if same {
			return d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", port))
		}
	}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil || addr != zito.DefaultServer {
		return conn, err
	}
	return &loginTee{Conn: conn, m: m}, nil
}

// loginTee reads the server's answer to the login as it goes by, for the address it holds.
type loginTee struct {
	net.Conn
	m    *sameMachine
	buf  []byte
	done bool
}

func (c *loginTee) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if !c.done && n > 0 {
		c.buf = append(c.buf, p[:n]...)
		if len(c.buf) >= 4 {
			length := int(binary.LittleEndian.Uint32(c.buf))
			switch {
			case length > 1<<16:
				c.done = true
			case len(c.buf) >= 4+length:
				c.done = true
				if r, e := proto.ParseLoginResponse(c.buf[4 : 4+length]); e == nil && r.OK && r.IP != nil {
					c.m.set(r.IP.String())
				}
			}
			if c.done {
				c.buf = nil
			}
		}
	}
	return n, err
}

// A run on the real Soulseek network of what one client does with another: browse, ask for user info, ask for a folder, and download a file
// (FEAT-0001 R29 to R31). It needs two accounts the owner gives (ZITO_TEST_SOULSEEK_USER and _PASSWORD, ZITO_TEST_SOULSEEK_USER2 and _PASSWORD2)
// and ZITO_TEST_SOULSEEK_PEER=1, and it makes no account. The first account shares one tiny file with a name nobody else has, and the second
// finds it, browses the first, and downloads the file. Both listen. The two accounts run on one machine, so a connection from one to the other is
// dialled at 127.0.0.1 when it is for this machine's public address (see sameMachine), and a router that cannot forward ports still makes the
// connections from other users fail. The file is 49 bytes of text.
func TestPeersOnTheRealSoulseekNetwork(t *testing.T) {
	user, pass := os.Getenv("ZITO_TEST_SOULSEEK_USER"), os.Getenv("ZITO_TEST_SOULSEEK_PASSWORD")
	user2, pass2 := os.Getenv("ZITO_TEST_SOULSEEK_USER2"), os.Getenv("ZITO_TEST_SOULSEEK_PASSWORD2")
	if user == "" || pass == "" || user2 == "" || pass2 == "" || os.Getenv("ZITO_TEST_SOULSEEK_PEER") != "1" {
		t.Skip("set both accounts and ZITO_TEST_SOULSEEK_PEER=1 to run two clients against each other on the real network")
	}
	var rnd [4]byte
	rand.Read(rnd[:])
	tag := hex.EncodeToString(rnd[:])
	name := "zitopeer" + tag + " demo.txt"
	content := []byte("a demo file of zito's own test, safe to ignore\n")
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, content, 0o600); err != nil {
		t.Fatal(err)
	}
	ix := share.NewIndex()
	ix.Set([]share.Entry{{Folder: "zitopeer" + tag, Rel: name, Path: p, Size: uint64(len(content))}})

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	// ZITO_TEST_SOULSEEK_MAPPORT=1 asks the router to forward both listen ports (UPnP, and NAT-PMP when ZITO_TEST_SOULSEEK_GATEWAY names the router)
	var mp *zito.PortMap
	if os.Getenv("ZITO_TEST_SOULSEEK_MAPPORT") == "1" {
		mp = &zito.PortMap{UPnP: true, Gateway: os.Getenv("ZITO_TEST_SOULSEEK_GATEWAY"), Lease: 10 * time.Minute, Name: "zito test"}
	}
	same := &sameMachine{}
	a, err := zito.Open(ctx, zito.Config{Username: user, Password: pass, Listen: ":2234", Dial: same.dial, MapPort: mp, Sharing: &zito.Sharing{Index: ix, Description: "zito test, safe to ignore"}})
	if err != nil {
		t.Fatalf("the first login: %v", err)
	}
	defer a.Close()
	b, err := zito.Open(ctx, zito.Config{Username: user2, Password: pass2, Listen: ":2235", Dial: same.dial, MapPort: mp})
	if err != nil {
		t.Fatalf("the second login: %v", err)
	}
	defer b.Close()

	// what happens to the ports and to the uploads is logged as it comes, and the first account's uploads are kept for the end
	uploaded := make(chan zito.Uploaded, 8)
	watch := func(name string, s *zito.Session) {
		for e := range s.Events() {
			switch v := e.(type) {
			case zito.PortMapped:
				t.Logf("%s: the router forwards port %d (%s, external address %s)", name, v.ExternalPort, v.Protocol, v.ExternalIP)
			case zito.PortMapFailed:
				t.Logf("%s: the port was not mapped: %v", name, v.Err)
			case zito.Uploaded:
				select {
				case uploaded <- v:
				default:
				}
			}
		}
	}
	go watch("first", a)
	go watch("second", b)

	// the first account must be in the network before it can be searched for: wait until a search of someone else has reached it
	for end := time.Now().Add(90 * time.Second); a.Stats().Seen == 0; time.Sleep(time.Second) {
		if time.Now().After(end) {
			t.Fatalf("no search of anyone reached the first account in 90 s, so it is not in the distributed network (parent %v). This is not about the second account", a.Stats().HasParent)
		}
	}
	t.Logf("the first account is in the network: %d searches reached it", a.Stats().Seen)
	// find the file from the second account, giving the first time to be heard of
	var virtual string
	heard, others := 0, 0
	for end := time.Now().Add(90 * time.Second); virtual == "" && time.Now().Before(end); {
		sctx, scancel := context.WithTimeout(ctx, 15*time.Second)
		ch, err := b.Search(sctx, "zitopeer"+tag, uint32(time.Now().UnixNano()))
		if err != nil {
			scancel()
			t.Fatalf("the search: %v", err)
		}
		for r := range ch {
			heard++
			if r.Username != user {
				others++
			}
			if r.Username == user && len(r.Files) > 0 {
				virtual = r.Files[0].Name
				scancel()
				break
			}
		}
		scancel()
	}
	if virtual == "" {
		sa, sb := a.Stats(), b.Stats()
		t.Fatalf("the shared file was not found from the second account. Answers the second account heard: %d, %d of them from users other than the first account. The first account: %d searches reached it, %d answers sent, %d could not be delivered, parent %v. The second account: %+v. If the first account saw the search and could not deliver, the two cannot reach each other: run them on different networks, or with ZITO_TEST_SOULSEEK_MAPPORT=1", heard, others, sa.Seen, sa.Answered, sa.Failed, sa.HasParent, sb)
	}
	t.Logf("found %q", virtual)

	list, err := b.Browse(ctx, user)
	if err != nil {
		t.Fatalf("browse: %v", err)
	}
	var found bool
	for _, d := range list.Public {
		for _, f := range d.Files {
			found = found || d.Path+`\`+f.Name == virtual
		}
	}
	t.Logf("browse: %d folders, the file listed: %v", len(list.Public), found)
	if !found {
		t.Error("the file was not in the browse list")
	}
	if info, err := b.UserInfo(ctx, user); err != nil || !strings.Contains(info.Description, "zito test") {
		t.Errorf("user info: %+v %v", info, err)
	}
	folder := virtual[:strings.LastIndex(virtual, `\`)]
	if fc, err := b.Folder(ctx, user, folder); err != nil || len(fc.Folders) == 0 {
		t.Errorf("folder: %+v %v", fc, err)
	}

	var got bytes.Buffer
	n, err := b.Download(ctx, user, virtual, &got, 0)
	if err != nil || n != uint64(len(content)) || !bytes.Equal(got.Bytes(), content) {
		t.Fatalf("download: %d bytes, %v", n, err)
	}
	t.Logf("downloaded %d bytes", n)
	select {
	case u := <-uploaded:
		t.Logf("the first account saw its upload end: %+v", u)
	case <-time.After(10 * time.Second):
		t.Error("the first account saw no upload end")
	}
}
