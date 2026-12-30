package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/gorilla/websocket"
)

// Terminal opens the WebSocket of an interactive shell in the session's folder
// (Requirement 10.7). cols and rows set the initial size; zero keeps the Core
// default. The credential travels in the request header. The caller closes the
// connection.
func (c *Client) Terminal(ctx context.Context, sessionID string, cols, rows int) (*websocket.Conn, error) {
	u, _ := url.Parse(c.endpoint(terminalRoute.expand(sessionID), nil))
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	q := url.Values{}
	if cols > 0 {
		q.Set("cols", strconv.Itoa(cols))
	}
	if rows > 0 {
		q.Set("rows", strconv.Itoa(rows))
	}
	u.RawQuery = q.Encode()
	h := http.Header{}
	if c.password != "" {
		req := &http.Request{Header: h}
		req.SetBasicAuth(c.user, c.password)
	}
	d := websocket.Dialer{Proxy: http.ProxyFromEnvironment}
	conn, resp, err := d.DialContext(ctx, u.String(), h)
	if err != nil {
		if resp != nil {
			defer resp.Body.Close()
			return nil, decodeAPIError(resp)
		}
		return nil, c.transport(terminalRoute, err)
	}
	return conn, nil
}
