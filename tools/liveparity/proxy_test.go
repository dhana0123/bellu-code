package main

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testKey = "sk-test-0123456789abcdef"

func newTestProxy(t *testing.T, h http.Handler) (*Proxy, *httptest.Server) {
	t.Helper()
	up := httptest.NewServer(h)
	t.Cleanup(up.Close)
	p, err := NewProxy(up.URL+"/v1", []string{testKey})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p, up
}

func TestProxyForwardsAndRecordsPerSide(t *testing.T) {
	p, _ := newTestProxy(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != testKey {
			t.Errorf("upstream got path %q key %q", r.URL.Path, r.Header.Get("x-api-key"))
		}
		w.WriteHeader(201)
		w.Write([]byte(`{"echo":` + string(b) + `}`))
	}))
	req, _ := http.NewRequest("POST", p.BaseURL("bellu")+"/messages", strings.NewReader(`{"a":1}`))
	req.Header.Set("x-api-key", testKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 201 || string(body) != `{"echo":{"a":1}}` {
		t.Fatalf("status %d body %s", resp.StatusCode, body)
	}
	ex := waitExchanges(p, "bellu")
	if len(ex) != 1 || len(p.Exchanges("oracle")) != 0 {
		t.Fatalf("slots: bellu %d oracle %d", len(ex), len(p.Exchanges("oracle")))
	}
	e := ex[0]
	if e.Method != "POST" || e.Path != "/messages" || e.Status != 201 || string(e.Body) != `{"a":1}` {
		t.Fatalf("exchange %+v", e)
	}
}

func TestProxyRedactsCredentials(t *testing.T) {
	p, _ := newTestProxy(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("echo " + testKey))
	}))
	req, _ := http.NewRequest("POST", p.BaseURL("oracle")+"/x?key="+testKey+"&alt=sse", strings.NewReader(`{"k":"`+testKey+`"}`))
	req.Header.Set("Authorization", "Bearer "+testKey)
	req.Header.Set("api-key", "other")
	req.Header.Set("X-Custom", "v-"+testKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	e := waitExchanges(p, "oracle")[0]
	if e.Headers["authorization"] != redacted || e.Headers["api-key"] != redacted {
		t.Fatalf("credential headers kept: %v", e.Headers)
	}
	all := e.Path + string(e.Body) + string(e.Response) + e.Headers["x-custom"]
	if strings.Contains(all, testKey) {
		t.Fatalf("key leaked: %s", all)
	}
	if !strings.Contains(e.Path, "alt=sse") {
		t.Fatalf("query lost: %s", e.Path)
	}
}

func TestProxyStreamsWithoutBuffering(t *testing.T) {
	release := make(chan struct{})
	p, _ := newTestProxy(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: one\n\n"))
		w.(http.Flusher).Flush()
		<-release
		w.Write([]byte("data: two\n\n"))
	}))
	resp, err := http.Post(p.BaseURL("bellu")+"/stream", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	rd := bufio.NewReader(resp.Body)
	got := make(chan string, 1)
	go func() { l, _ := rd.ReadString('\n'); got <- l }()
	select {
	case l := <-got:
		if l != "data: one\n" {
			t.Fatalf("first line %q", l)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("first event was buffered until upstream finished")
	}
	close(release)
	rest, _ := io.ReadAll(rd)
	if !strings.Contains(string(rest), "data: two") {
		t.Fatalf("rest %q", rest)
	}
	// The recording lands after the stream ends.
	ex := waitExchanges(p, "bellu")
	if len(ex) != 1 || string(ex[0].Response) != "data: one\n\ndata: two\n\n" {
		t.Fatalf("recorded %+v", ex)
	}
}

func TestRedirectable(t *testing.T) {
	if !Redirectable("xai") || !Redirectable("anthropic") || Redirectable("nope") {
		t.Fatal("redirectable set changed")
	}
}

// waitExchanges returns the recordings of side once at least one exists; the
// proxy records after the response body has been forwarded.
func waitExchanges(p *Proxy, side string) []Exchange {
	deadline := time.Now().Add(2 * time.Second)
	for len(p.Exchanges(side)) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	return p.Exchanges(side)
}

func TestRedactJSONEscapedSecret(t *testing.T) {
	p, err := NewProxy("http://127.0.0.1:1", []string{"aaaaaaa&", "k<e>y\"q\\z1"})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"a":"aaaaaaa\u0026","b":"k\u003ce\u003ey\"q\\z1","c":"k<e>y\"q\\z1"}`
	got := string(p.redactBody([]byte(body)))
	for _, leak := range []string{"aaaaaaa", "u003ce", "z1"} {
		if strings.Contains(got, leak) {
			t.Fatalf("leaked %q in %s", leak, got)
		}
	}
}
