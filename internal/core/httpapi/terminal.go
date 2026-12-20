package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"
)

// TerminalPath is the WebSocket route of an interactive shell in a session's
// folder. It is mounted next to the contract routes, not declared in it: the
// contract describes JSON and SSE operations, and a WebSocket is neither.
const TerminalPath = "GET /api/session/{id}/terminal"

const (
	terminalDefaultCols = 80
	terminalDefaultRows = 24
	terminalMaxSize     = 1000
	terminalReadBuf     = 32 << 10
	// terminalMaxFrame bounds one client frame (typed or pasted input).
	terminalMaxFrame = 1 << 20
	terminalKillWait = 2 * time.Second
)

// terminalControl is a text frame from the client. Binary frames are input.
type terminalControl struct {
	Type string `json:"type"` // "resize" or "input"
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
	Data string `json:"data,omitempty"`
}

// sessionTerminal upgrades to a WebSocket and runs the user's shell in the
// session's folder on a pseudo-terminal: binary frames from the client are
// keystrokes, text frames are JSON controls (resize), and the shell's output
// comes back as binary frames. The shell ends when the socket closes, and the
// socket closes when the shell exits. The front door has authenticated the
// request; the origin check stops other web sites from opening a shell.
func (c *Core) sessionTerminal(w http.ResponseWriter, r *http.Request) {
	sess, err := c.d.Store.GetSession(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	paths, err := c.resolveSessionRoot(sess)
	if err != nil {
		http.Error(w, "session folder is not available", http.StatusConflict)
		return
	}
	if !terminalOriginAllowed(r) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return
	}
	cols := clampSize(r.URL.Query().Get("cols"), terminalDefaultCols)
	rows := clampSize(r.URL.Query().Get("rows"), terminalDefaultRows)

	up := websocket.Upgrader{ReadBufferSize: 4096, WriteBufferSize: terminalReadBuf, CheckOrigin: terminalOriginAllowed}
	conn, err := up.Upgrade(w, r, nil)
	if err != nil {
		return // Upgrade has answered the request.
	}
	defer conn.Close()
	conn.SetReadLimit(terminalMaxFrame)

	cmd := exec.Command(userShell())
	cmd.Dir = paths.Root()
	cmd.Env = append(terminalEnv(os.Environ()), "TERM=xterm-256color", "COLORTERM=truecolor")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte("Could not start a shell: "+err.Error()+"\r\n"))
		_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseInternalServerErr, "shell failed"))
		return
	}
	var once sync.Once
	stop := func() {
		once.Do(func() {
			_ = tty.Close()
			if cmd.Process != nil {
				// The shell leads its own session (pty.Start sets it), so the
				// signal reaches the commands it started too.
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)
				done := make(chan struct{})
				go func() { _ = cmd.Wait(); close(done) }()
				select {
				case <-done:
				case <-time.After(terminalKillWait):
					_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
					<-done
				}
			}
		})
	}
	defer stop()

	var writeMu sync.Mutex
	send := func(kind int, b []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return conn.WriteMessage(kind, b)
	}
	// Shell output to the client. A finished shell closes the socket.
	go func() {
		buf := make([]byte, terminalReadBuf)
		for {
			n, err := tty.Read(buf)
			if n > 0 {
				if send(websocket.BinaryMessage, buf[:n]) != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		writeMu.Lock()
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "shell exited"), time.Now().Add(time.Second))
		writeMu.Unlock()
		_ = conn.Close()
	}()
	// Client input to the shell.
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		switch kind {
		case websocket.BinaryMessage:
			if _, err := tty.Write(data); err != nil && !errors.Is(err, io.EOF) {
				return
			}
		case websocket.TextMessage:
			var ctl terminalControl
			if json.Unmarshal(data, &ctl) != nil {
				continue
			}
			switch ctl.Type {
			case "resize":
				if ctl.Cols > 0 && ctl.Rows > 0 && ctl.Cols <= terminalMaxSize && ctl.Rows <= terminalMaxSize {
					_ = pty.Setsize(tty, &pty.Winsize{Cols: uint16(ctl.Cols), Rows: uint16(ctl.Rows)})
				}
			case "input":
				if _, err := tty.Write([]byte(ctl.Data)); err != nil {
					return
				}
			}
		}
	}
}

// editorVars are variables an editor's integrated terminal sets for its own
// shell integration. The server inherits them when it is started from such a
// terminal, and a shell started here would then run that editor's prompt hooks
// ("__vsc_prompt_cmd_original: command not found").
var editorVars = []string{"PROMPT_COMMAND", "TERM_PROGRAM", "TERM_PROGRAM_VERSION", "ELECTRON_RUN_AS_NODE", "GIT_ASKPASS"}
var editorPrefixes = []string{"VSCODE_", "KIRO_", "CURSOR_"}

// terminalEnv is env without the editor shell-integration variables.
func terminalEnv(env []string) []string {
	out := make([]string, 0, len(env))
next:
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		for _, v := range editorVars {
			if name == v {
				continue next
			}
		}
		for _, p := range editorPrefixes {
			if strings.HasPrefix(name, p) {
				continue next
			}
		}
		out = append(out, kv)
	}
	return out
}

// userShell is $SHELL, else bash, else sh.
func userShell() string {
	if s := os.Getenv("SHELL"); s != "" {
		if _, err := exec.LookPath(s); err == nil {
			return s
		}
	}
	for _, s := range []string{"/bin/bash", "/bin/sh"} {
		if _, err := os.Stat(s); err == nil {
			return s
		}
	}
	return "sh"
}

func clampSize(v string, def int) int {
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > terminalMaxSize {
		return def
	}
	return n
}

// terminalOriginAllowed accepts a request without an Origin header (not a
// browser), one from the server's own host, and one from a loopback page (the
// web app's dev server proxies here from another local port). Any other web
// site is refused, so it cannot open a shell through the user's browser.
func terminalOriginAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if u.Host == r.Host {
		return true
	}
	host := u.Hostname()
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
