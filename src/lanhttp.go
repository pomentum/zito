package src

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// A small HTTP/1.1 client for the one thing the port mapping needs: a request to a router on the local network, over plain HTTP. It is not
// net/http on purpose. That package carries a proxy, HTTP/2 and name handling this client never uses, and it has had flaws in them: a
// library that reads what a router says should not take them in (govulncheck found three, in Go 1.27.4).
const (
	lanHeaderLimit = 16 << 10
	lanWait        = 5 * time.Second
)

type lanResponse struct {
	Status int
	Header map[string]string // names in lower case
	Body   []byte
}

// lanDo sends one request and reads the whole answer, which is at most limit bytes. It follows no redirect and reuses no connection.
func lanDo(ctx context.Context, method, rawURL string, header map[string]string, body []byte, limit int) (lanResponse, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "http" || u.Hostname() == "" {
		return lanResponse{}, errors.New("the address is not a plain http one")
	}
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), "80")
	}
	ctx, cancel := context.WithTimeout(ctx, lanWait)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", host)
	if err != nil {
		return lanResponse{}, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(lanWait))

	var req bytes.Buffer
	fmt.Fprintf(&req, "%s %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\nUser-Agent: zito\r\n", method, u.RequestURI(), u.Host)
	for k, v := range header {
		if strings.ContainsAny(k+v, "\r\n") {
			return lanResponse{}, errors.New("a header holds a line break")
		}
		fmt.Fprintf(&req, "%s: %s\r\n", k, v)
	}
	if body != nil {
		fmt.Fprintf(&req, "Content-Length: %d\r\n", len(body))
	}
	req.WriteString("\r\n")
	req.Write(body)
	if _, err := conn.Write(req.Bytes()); err != nil {
		return lanResponse{}, err
	}

	rd := bufio.NewReader(io.LimitReader(conn, int64(limit)+lanHeaderLimit+64))
	res, err := readHead(rd)
	if err != nil {
		return lanResponse{}, err
	}
	if strings.EqualFold(res.Header["transfer-encoding"], "chunked") {
		res.Body, err = readChunked(rd, limit)
	} else if n, ok := res.Header["content-length"]; ok {
		size, perr := strconv.Atoi(n)
		if perr != nil || size < 0 || size > limit {
			return lanResponse{}, errors.New("the answer is longer than it may be")
		}
		res.Body = make([]byte, size)
		_, err = io.ReadFull(rd, res.Body)
	} else {
		res.Body, err = io.ReadAll(io.LimitReader(rd, int64(limit)+1)) // to the end of the connection
		if err == nil && len(res.Body) > limit {
			err = errors.New("the answer is longer than it may be")
		}
	}
	if err != nil {
		return lanResponse{}, err
	}
	return res, nil
}

// readHead reads the status line and the headers of an answer, from a request or from an SSDP reply.
func readHead(rd *bufio.Reader) (lanResponse, error) {
	res := lanResponse{Header: map[string]string{}}
	used := 0
	line := func() (string, error) {
		s, err := rd.ReadString('\n')
		used += len(s)
		if used > lanHeaderLimit {
			return "", errors.New("the headers are too long")
		}
		return strings.TrimRight(s, "\r\n"), err
	}
	first, err := line()
	if err != nil && first == "" {
		return res, err
	}
	f := strings.Fields(first)
	if len(f) < 2 || !strings.HasPrefix(f[0], "HTTP/1.") {
		return res, errors.New("the answer is not HTTP")
	}
	if res.Status, err = strconv.Atoi(f[1]); err != nil {
		return res, errors.New("the answer has no status")
	}
	for {
		l, err := line()
		if l == "" {
			return res, nil // the empty line, or the end of an SSDP reply that has no body
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return res, err
		}
		if k, v, ok := strings.Cut(l, ":"); ok {
			res.Header[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
		if err != nil {
			return res, nil
		}
	}
}

// readChunked reads a body sent in chunks, up to limit bytes.
func readChunked(rd *bufio.Reader, limit int) ([]byte, error) {
	var out []byte
	for {
		l, err := rd.ReadString('\n')
		if err != nil {
			return nil, err
		}
		size, err := strconv.ParseInt(strings.TrimSpace(strings.SplitN(l, ";", 2)[0]), 16, 32)
		if err != nil || size < 0 || int(size) > limit-len(out) {
			return nil, errors.New("a chunk of the answer is not valid or too long")
		}
		if size == 0 {
			return out, nil // the trailer, if any, is not read
		}
		chunk := make([]byte, size)
		if _, err := io.ReadFull(rd, chunk); err != nil {
			return nil, err
		}
		out = append(out, chunk...)
		if _, err := rd.Discard(2); err != nil { // the CRLF after the chunk
			return nil, err
		}
	}
}
