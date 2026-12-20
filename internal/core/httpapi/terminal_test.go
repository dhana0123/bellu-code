package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func dialTerminal(t *testing.T, srv *httptest.Server, id string, header http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	u := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/session/" + id + "/terminal?cols=100&rows=30"
	return websocket.DefaultDialer.Dial(u, header)
}

// readUntil collects output frames until want appears or the time runs out.
func readUntil(t *testing.T, c *websocket.Conn, want string) string {
	t.Helper()
	var got strings.Builder
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_ = c.SetReadDeadline(deadline)
		_, b, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("read: %v (output so far %q)", err, got.String())
		}
		got.Write(b)
		if strings.Contains(got.String(), want) {
			return got.String()
		}
	}
	t.Fatalf("no %q in %q", want, got.String())
	return ""
}

func TestSessionTerminal(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	srv := httptest.NewServer(e.mux)
	defer srv.Close()

	c, _, err := dialTerminal(t, srv, s.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// Runs in the session folder, on a terminal of the requested size.
	if err := c.WriteMessage(websocket.BinaryMessage, []byte("pwd; stty size; echo done-$((40+2))\n")); err != nil {
		t.Fatal(err)
	}
	out := readUntil(t, c, "done-42")
	if !strings.Contains(out, e.dir) || !strings.Contains(out, "30 100") {
		t.Fatalf("output %q: want folder %s and size 30 100", out, e.dir)
	}
	// A resize control changes the terminal size.
	if err := c.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":120,"rows":40}`)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	_ = c.WriteMessage(websocket.BinaryMessage, []byte("stty size; echo sized-$((1+1))\n"))
	if out := readUntil(t, c, "sized-2"); !strings.Contains(out, "40 120") {
		t.Fatalf("after resize %q", out)
	}
	// Exiting the shell closes the socket.
	_ = c.WriteMessage(websocket.BinaryMessage, []byte("exit\n"))
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		if _, _, err := c.ReadMessage(); err != nil {
			if !websocket.IsCloseError(err, websocket.CloseNormalClosure) && !strings.Contains(err.Error(), "EOF") {
				t.Logf("closed with %v", err)
			}
			break
		}
	}
}

func TestSessionTerminalRefusesOtherSites(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	srv := httptest.NewServer(e.mux)
	defer srv.Close()
	_, res, err := dialTerminal(t, srv, s.ID, http.Header{"Origin": {"https://evil.example"}})
	if err == nil || res == nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin: err=%v res=%v", err, res)
	}
	c, _, err := dialTerminal(t, srv, s.ID, http.Header{"Origin": {"http://127.0.0.1:3000"}})
	if err != nil {
		t.Fatalf("loopback origin refused: %v", err)
	}
	c.Close()
	if _, res, err := dialTerminal(t, srv, "ses_missing", nil); err == nil || res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown session: err=%v res=%v", err, res)
	}
}

func TestTerminalEnvDropsEditorShellIntegration(t *testing.T) {
	got := terminalEnv([]string{
		"PATH=/bin", "HOME=/home/u", "PROMPT_COMMAND=__vsc_prompt_cmd_original", "VSCODE_INJECTION=1",
		"TERM_PROGRAM=vscode", "KIRO_PID=3", "GIT_ASKPASS=/x/askpass.sh", "LANG=C.UTF-8",
	})
	want := []string{"PATH=/bin", "HOME=/home/u", "LANG=C.UTF-8"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("env = %v, want %v", got, want)
	}
}
