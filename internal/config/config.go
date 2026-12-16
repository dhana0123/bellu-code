// Package config reads bellud configuration from the environment.
package config

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
)

const (
	DefaultHostname = "127.0.0.1"
	DefaultPort     = 4096
)

// Config is the resolved bellud configuration.
type Config struct {
	Password string
	Hostname string
	Port     int
	CORS     string
	WebDist  string
}

// Load reads configuration through getenv (use os.Getenv in production).
// Only BELLU_* names are read.
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Password: getenv("BELLU_PASSWORD"),
		Hostname: getenv("BELLU_HOSTNAME"),
		Port:     DefaultPort,
		CORS:     getenv("BELLU_CORS"),
		WebDist:  getenv("BELLU_WEB_DIST"),
	}
	if c.Hostname == "" {
		c.Hostname = DefaultHostname
	}
	if raw := getenv("BELLU_PORT"); raw != "" {
		p, err := strconv.Atoi(raw)
		if err != nil || p < 0 || p > 65535 {
			return c, fmt.Errorf("invalid BELLU_PORT %q", raw)
		}
		c.Port = p
	}
	return c, nil
}

// LoadEnv loads configuration from the process environment.
func LoadEnv() (Config, error) { return Load(os.Getenv) }

// Addr returns host:port for listening.
func (c Config) Addr() string {
	return net.JoinHostPort(c.Hostname, strconv.Itoa(c.Port))
}

// Warnings returns non-fatal configuration warnings.
func (c Config) Warnings() []string {
	if c.Password == "" && !isLoopback(c.Hostname) {
		return []string{fmt.Sprintf("hostname %q is not loopback and no password is set; the server is unauthenticated", c.Hostname)}
	}
	return nil
}

// ValidateListen returns an error when hostname is not a loopback address
// (127.0.0.0/8, ::1 or "localhost") and no password is set (Requirement 12.7).
func ValidateListen(hostname, password string) error {
	if password == "" && !isLoopback(hostname) {
		return fmt.Errorf("a password is required to listen on %s (set server.password or BELLU_PASSWORD)", hostname)
	}
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ConfigDir returns ~/.config/bellucode.
func ConfigDir() (string, error) { return homeJoin(".config", "bellucode") }

// DataDir returns ~/.local/share/bellu.
func DataDir() (string, error) { return homeJoin(".local", "share", "bellu") }

func homeJoin(parts ...string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(append([]string{home}, parts...)...), nil
}
