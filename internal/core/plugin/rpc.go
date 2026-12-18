package plugin

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
)

// MaxMessage is the largest JSON-RPC message, in bytes, either way.
const MaxMessage = 8 << 20

// ErrClosed means the plugin process went away.
var ErrClosed = errors.New("plugin: connection closed")

type rpcMessage struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method,omitempty"`
	Params  json.RawMessage  `json:"params,omitempty"`
	Result  json.RawMessage  `json:"result,omitempty"`
	Error   *RPCError        `json:"error,omitempty"`
}

// RPCError is a JSON-RPC error object.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string { return fmt.Sprintf("plugin error %d: %s", e.Code, e.Message) }

// Server answers the requests a plugin sends to the host. A returned
// *RPCError is sent as it is; any other error becomes an internal error.
type Server func(ctx context.Context, method string, params json.RawMessage) (any, error)

// conn is one JSON-RPC 2.0 connection with newline-delimited messages.
// Both sides may send requests and notifications.
type conn struct {
	w      io.Writer
	wmu    sync.Mutex
	notify func(method string, params json.RawMessage)
	serve  Server
	// ctx bounds the host's answers to plugin requests; it ends with the
	// connection.
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	next    int64
	waiting map[string]chan rpcMessage
	err     error
	done    chan struct{}
}

func newConn(r io.Reader, w io.Writer, notify func(string, json.RawMessage), serve Server) *conn {
	ctx, cancel := context.WithCancel(context.Background())
	c := &conn{w: w, notify: notify, serve: serve, ctx: ctx, cancel: cancel, waiting: map[string]chan rpcMessage{}, done: make(chan struct{})}
	go c.read(r)
	return c
}

// answer runs one plugin request on its own goroutine, so a request that
// waits (a permission question) never blocks the reader.
func (c *conn) answer(id *json.RawMessage, method string, params json.RawMessage) {
	if c.serve == nil {
		_ = c.send(rpcMessage{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: -32601, Message: "the host has no method " + method}})
		return
	}
	res, err := c.serve(c.ctx, method, params)
	if err != nil {
		var re *RPCError
		if !errors.As(err, &re) {
			re = &RPCError{Code: -32603, Message: err.Error()}
		}
		_ = c.send(rpcMessage{JSONRPC: "2.0", ID: id, Error: re})
		return
	}
	raw, err := json.Marshal(res)
	if err != nil {
		_ = c.send(rpcMessage{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: -32603, Message: err.Error()}})
		return
	}
	_ = c.send(rpcMessage{JSONRPC: "2.0", ID: id, Result: raw})
}

func (c *conn) read(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), MaxMessage)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var m rpcMessage
		if err := json.Unmarshal(line, &m); err != nil || m.JSONRPC != "2.0" {
			continue // not protocol output; ignore it
		}
		if m.ID == nil {
			if m.Method != "" && c.notify != nil {
				c.notify(m.Method, m.Params)
			}
			continue
		}
		if m.Method != "" {
			go c.answer(m.ID, m.Method, m.Params)
			continue
		}
		c.mu.Lock()
		ch, ok := c.waiting[string(*m.ID)]
		delete(c.waiting, string(*m.ID))
		c.mu.Unlock()
		if ok {
			ch <- m
		}
	}
	err := sc.Err()
	if err == nil {
		err = ErrClosed
	} else {
		err = fmt.Errorf("%w: %v", ErrClosed, err)
	}
	c.cancel()
	c.mu.Lock()
	c.err = err
	for id, ch := range c.waiting {
		close(ch)
		delete(c.waiting, id)
	}
	c.mu.Unlock()
	close(c.done)
}

func (c *conn) send(m rpcMessage) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(b) > MaxMessage {
		return fmt.Errorf("plugin: message of %d bytes is too large", len(b))
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err = c.w.Write(append(b, '\n'))
	return err
}

// Call sends a request and waits for its answer or ctx.
func (c *conn) Call(ctx context.Context, method string, params, result any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return err
	}
	c.next++
	id := json.RawMessage(strconv.FormatInt(c.next, 10))
	ch := make(chan rpcMessage, 1)
	c.waiting[string(id)] = ch
	c.mu.Unlock()
	if err := c.send(rpcMessage{JSONRPC: "2.0", ID: &id, Method: method, Params: raw}); err != nil {
		c.mu.Lock()
		delete(c.waiting, string(id))
		c.mu.Unlock()
		return fmt.Errorf("%w: %v", ErrClosed, err)
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return ErrClosed
		}
		if m.Error != nil {
			return m.Error
		}
		if result == nil || len(m.Result) == 0 {
			return nil
		}
		if err := json.Unmarshal(m.Result, result); err != nil {
			return fmt.Errorf("plugin: bad result of %s: %v", method, err)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.waiting, string(id))
		c.mu.Unlock()
		_ = c.Notify("$/cancel", map[string]any{"id": id})
		return ctx.Err()
	}
}

// Notify sends a notification.
func (c *conn) Notify(method string, params any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.send(rpcMessage{JSONRPC: "2.0", Method: method, Params: raw})
}
