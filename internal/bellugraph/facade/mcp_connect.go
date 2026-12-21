package facade

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// inProcessIdentity is the audit identity of the in-process read session.
const inProcessIdentity = "in-process-read"

// ConnectMCP opens an in-process MCP client session against e's MCP handler
// with the read role. It serves the graph tools and the Config.MCPExtras tools,
// and annotate_entity is refused because the caller never holds the write
// role. The caller closes the session. It fails when e is not ready.
func ConnectMCP(ctx context.Context, e Engine) (*mcp.ClientSession, error) {
	if e == nil {
		return nil, ErrUnavailable
	}
	if s, ok := e.(Stateful); ok && s.State().Kind != StateReady {
		return nil, ErrUnavailable
	}
	h := e.MCPHandler()
	if h == nil {
		return nil, ErrUnavailable
	}
	c := mcp.NewClient(&mcp.Implementation{Name: "bellu-agent", Version: "1"}, nil)
	return c.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             "http://in-process.invalid/mcp",
		HTTPClient:           &http.Client{Transport: handlerRT{h: h}},
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}, nil)
}

// handlerRT serves requests by calling an http.Handler directly, streaming the
// response body, with a read-role Caller on each request.
type handlerRT struct{ h http.Handler }

func (t handlerRT) RoundTrip(r *http.Request) (*http.Response, error) {
	ctx := WithCaller(r.Context(), Caller{Role: RoleRead, Identity: inProcessIdentity})
	req := r.Clone(ctx)
	if req.Body == nil {
		req.Body = http.NoBody
	}
	req.RequestURI = req.URL.RequestURI()
	pr, pw := io.Pipe()
	rw := &pipeWriter{pw: pw, header: http.Header{}, ready: make(chan struct{})}
	go func() {
		defer func() {
			if v := recover(); v != nil {
				pw.CloseWithError(errors.New("handler panic"))
			}
			rw.writeHeader(http.StatusOK)
			pw.Close()
		}()
		t.h.ServeHTTP(rw, req)
	}()
	select {
	case <-rw.ready:
	case <-ctx.Done():
		pr.CloseWithError(ctx.Err())
		return nil, ctx.Err()
	}
	return &http.Response{
		Status: http.StatusText(rw.status), StatusCode: rw.status, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: rw.header.Clone(), Body: pr, Request: r, ContentLength: -1,
	}, nil
}

type pipeWriter struct {
	pw     *io.PipeWriter
	header http.Header
	once   sync.Once
	ready  chan struct{}
	status int
}

func (w *pipeWriter) Header() http.Header { return w.header }

func (w *pipeWriter) writeHeader(code int) {
	w.once.Do(func() { w.status = code; close(w.ready) })
}

func (w *pipeWriter) WriteHeader(code int) { w.writeHeader(code) }

func (w *pipeWriter) Write(b []byte) (int, error) {
	w.writeHeader(http.StatusOK)
	return w.pw.Write(b)
}

// Flush is a no-op: pipe writes reach the reader immediately.
func (w *pipeWriter) Flush() {}
