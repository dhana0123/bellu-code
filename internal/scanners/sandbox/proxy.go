package sandbox

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// OSVHost is the public advisory host (Req 32.3).
const OSVHost = "api.osv.dev"

// AllowList builds the CONNECT host allow-list: the BSKG URL host and, unless
// the user disabled the public fallback, api.osv.dev (Req 32.3, 32.17).
func AllowList(bskgURL string, osvFallback bool) []string {
	var hosts []string
	if bskgURL != "" {
		if u, err := url.Parse(bskgURL); err == nil && u.Hostname() != "" {
			hosts = append(hosts, strings.ToLower(u.Hostname()))
		}
	}
	if osvFallback {
		hosts = append(hosts, OSVHost)
	}
	return hosts
}

// Proxy is a CONNECT-only proxy on a Unix socket. Targets must be host:443
// with host in the allow-list; everything else gets 403 and a host-only log.
type Proxy struct {
	Path  string
	amu   sync.RWMutex
	allow map[string]bool
	ln    net.Listener
	log   *slog.Logger
	dial  func(ctx context.Context, addr string) (net.Conn, error)
	wg    sync.WaitGroup
}

// StartProxy listens on <runDir>/egress-<pid>.sock (0600) and serves until
// Close. The run dir is created 0700.
func StartProxy(runDir string, hosts []string, log *slog.Logger) (*Proxy, error) {
	return startProxy(runDir, hosts, log, nil)
}

func startProxy(runDir string, hosts []string, log *slog.Logger, dial func(context.Context, string) (net.Conn, error)) (*Proxy, error) {
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(runDir, fmt.Sprintf("egress-%d.sock", os.Getpid()))
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	if log == nil {
		log = slog.Default()
	}
	if dial == nil {
		d := &net.Dialer{Timeout: 10 * time.Second}
		dial = func(ctx context.Context, a string) (net.Conn, error) { return d.DialContext(ctx, "tcp", a) }
	}
	p := &Proxy{Path: path, allow: map[string]bool{}, ln: ln, log: log, dial: dial}
	for _, h := range hosts {
		p.allow[strings.ToLower(h)] = true
	}
	p.wg.Add(1)
	go p.serve()
	return p, nil
}

// SetAllow replaces the host allow-list. Later CONNECTs use the new list.
func (p *Proxy) SetAllow(hosts []string) {
	m := map[string]bool{}
	for _, h := range hosts {
		m[strings.ToLower(h)] = true
	}
	p.amu.Lock()
	p.allow = m
	p.amu.Unlock()
}

// Close stops the listener, waits for handlers and removes the socket.
func (p *Proxy) Close() error {
	err := p.ln.Close()
	p.wg.Wait()
	_ = os.Remove(p.Path)
	return err
}

func (p *Proxy) serve() {
	defer p.wg.Done()
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		p.wg.Add(1)
		go func() { defer p.wg.Done(); p.handle(c) }()
	}
}

// Permitted reports whether a CONNECT authority is allowed.
func (p *Proxy) Permitted(authority string) (string, bool) {
	host, port, err := net.SplitHostPort(authority)
	if err != nil || port != "443" {
		return "", false
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	// IP literals and bracketed hosts are never on the list.
	p.amu.RLock()
	listed := p.allow[host]
	p.amu.RUnlock()
	if net.ParseIP(host) != nil || !listed {
		return host, false
	}
	return host, true
}

func (p *Proxy) handle(c net.Conn) {
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	br := bufio.NewReaderSize(c, 4096)
	line, err := br.ReadString('\n')
	if err != nil || len(line) > 2048 {
		return
	}
	parts := strings.Fields(line)
	// Drain headers.
	for {
		h, err := br.ReadString('\n')
		if err != nil {
			return
		}
		if strings.TrimSpace(h) == "" {
			break
		}
	}
	_ = c.SetReadDeadline(time.Time{})
	if len(parts) < 2 || parts[0] != "CONNECT" {
		_, _ = io.WriteString(c, "HTTP/1.1 403 Forbidden\r\n\r\n")
		return
	}
	host, ok := p.Permitted(parts[1])
	if !ok {
		p.log.Warn("egress denied", "host", host) // host only, never path or payload
		_, _ = io.WriteString(c, "HTTP/1.1 403 Forbidden\r\n\r\n")
		return
	}
	up, err := p.dial(context.Background(), net.JoinHostPort(host, "443"))
	if err != nil {
		_, _ = io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
		return
	}
	defer up.Close()
	if _, err := io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(up, br); closeWrite(up); done <- struct{}{} }()
	go func() { _, _ = io.Copy(c, up); closeWrite(c); done <- struct{}{} }()
	<-done
	<-done
}

func closeWrite(c net.Conn) {
	type cw interface{ CloseWrite() error }
	if x, ok := c.(cw); ok {
		_ = x.CloseWrite()
	}
}
