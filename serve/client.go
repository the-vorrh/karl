package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"syscall"
)

// ErrNotRunning says nothing is serving in karl's folder.
var ErrNotRunning = errors.New("karl is not running")

// Client asks the karl serving in a folder. It is for the command line and
// for the MCP shim, which hold nothing themselves.
type Client struct {
	dir  string
	http *http.Client
	// harness says who asks, and may be empty.
	harness string
	// session and home are the asker's, and may be empty.
	session, home string
}

// From is the client, saying for karl's journal which session asks, and
// from what directory.
func (c *Client) From(session, home string) *Client {
	from := *c
	from.session, from.home = session, home
	return &from
}

// As is the client, saying which harness asks, for karl's measuring.
func (c *Client) As(harness string) *Client {
	as := *c
	as.harness = harness
	return &as
}

// NewClient is a client of the karl whose folder is dir.
func NewClient(dir string) *Client {
	path := filepath.Join(dir, socketName)
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", path)
	}
	transport := &http.Transport{DialContext: dial, DisableKeepAlives: true}
	return &Client{dir: dir, http: &http.Client{Transport: transport}}
}

// Ask puts a JSON request to karl. A reply with a Reason and no Answer is
// karl saying why it cannot, and is not an error. Ending ctx ends the work
// karl does for it.
func (c *Client) Ask(ctx context.Context, request []byte) (Reply, error) {
	var reply Reply
	if len(request) > MaxRequest {
		reply.Reason = "the request is over 65536 bytes"
		return reply, nil
	}
	err := c.call(ctx, http.MethodPost, "/ask", request, &reply)
	return reply, err
}

// Status asks karl what it is doing.
func (c *Client) Status(ctx context.Context) (Status, error) {
	var status Status
	err := c.call(ctx, http.MethodGet, "/status", nil, &status)
	return status, err
}

// call makes one request over the socket and reads its JSON.
func (c *Client) call(
	ctx context.Context, method, path string, body []byte, into any,
) error {
	request, err := http.NewRequestWithContext(ctx, method,
		"http://karl"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	for name, value := range map[string]string{
		harnessHeader: c.harness, sessionHeader: escaped(c.session),
		homeHeader: escaped(c.home),
	} {
		if value != "" {
			request.Header.Set(name, value)
		}
	}
	response, err := c.http.Do(request)
	absent := errors.Is(err, syscall.ENOENT)
	if absent || errors.Is(err, syscall.ECONNREFUSED) {
		const none = "%w: nothing answers in %s"
		return fmt.Errorf(none, ErrNotRunning, c.dir)
	}

	if err != nil {
		return err
	}
	// An escaped answer is at most six times as long as it was.
	err = json.NewDecoder(io.LimitReader(response.Body, 7*MaxAnswer)).
		Decode(into)
	return errors.Join(err, response.Body.Close())
}
