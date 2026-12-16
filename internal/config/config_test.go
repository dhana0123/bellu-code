package config

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/migrate/legacynames"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestDefaults(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Hostname != "127.0.0.1" || c.Port != 4096 || c.Password != "" || c.Addr() != "127.0.0.1:4096" {
		t.Fatalf("unexpected defaults: %+v addr=%s", c, c.Addr())
	}
	if len(c.Warnings()) != 0 {
		t.Fatalf("unexpected warnings: %v", c.Warnings())
	}
}

func TestPasswordPrecedence(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"bellu only", map[string]string{"BELLU_PASSWORD": "b"}, "b"},
		{"legacy-prefixed name ignored", map[string]string{legacynames.EnvPrefix + "PASSWORD": "o"}, ""},
		{"none", nil, ""},
	}
	for _, tc := range cases {
		c, err := Load(env(tc.env))
		if err != nil || c.Password != tc.want {
			t.Errorf("%s: got %q err=%v, want %q", tc.name, c.Password, err, tc.want)
		}
	}
}

func TestOverridesAndPortValidation(t *testing.T) {
	c, err := Load(env(map[string]string{
		"BELLU_HOSTNAME": "0.0.0.0", "BELLU_PORT": "5000",
		"BELLU_CORS": "http://x", "BELLU_WEB_DIST": "/w",
	}))
	if err != nil || c.Addr() != "0.0.0.0:5000" || c.CORS != "http://x" || c.WebDist != "/w" {
		t.Fatalf("got %+v err=%v", c, err)
	}
	for _, bad := range []string{"abc", "-1", "70000"} {
		if _, err := Load(env(map[string]string{"BELLU_PORT": bad})); err == nil {
			t.Errorf("port %q should fail", bad)
		}
	}
}

func TestWarnings(t *testing.T) {
	for _, h := range []string{"127.0.0.1", "localhost", "::1"} {
		if w := (Config{Hostname: h}).Warnings(); len(w) != 0 {
			t.Errorf("%s: unexpected warning %v", h, w)
		}
	}
	if w := (Config{Hostname: "0.0.0.0"}).Warnings(); len(w) != 1 {
		t.Errorf("expected warning for non-loopback without password")
	}
	if w := (Config{Hostname: "0.0.0.0", Password: "p"}).Warnings(); len(w) != 0 {
		t.Errorf("no warning expected with password: %v", w)
	}
}

func TestPathHelpers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cd, err := ConfigDir()
	if err != nil || cd != filepath.Join(home, ".config", "bellucode") {
		t.Errorf("ConfigDir = %q, %v", cd, err)
	}
	dd, err := DataDir()
	if err != nil || dd != filepath.Join(home, ".local", "share", "bellu") {
		t.Errorf("DataDir = %q, %v", dd, err)
	}
}

func TestLoadEnv(t *testing.T) {
	t.Setenv("BELLU_PASSWORD", "from-env")
	t.Setenv("BELLU_PORT", "")
	c, err := LoadEnv()
	if err != nil || c.Password != "from-env" {
		t.Fatalf("got %+v err=%v", c, err)
	}
}

func TestValidateListen(t *testing.T) {
	for _, h := range []string{"127.0.0.1", "127.1.2.3", "::1", "localhost", "0.0.0.0", "192.168.1.5", "example.com"} {
		loop := isLoopback(h)
		if err := ValidateListen(h, ""); (err == nil) != loop {
			t.Errorf("%s without password: err=%v", h, err)
		}
		if err := ValidateListen(h, "pw"); err != nil {
			t.Errorf("%s with password: %v", h, err)
		}
	}
	if err := ValidateListen("0.0.0.0", ""); err == nil || !strings.Contains(err.Error(), "a password is required") {
		t.Errorf("message: %v", err)
	}
}

func TestLoadPostureCustomDir(t *testing.T) {
	env := func(k string) (string, bool) { return " /x ", k == "BELLU_POSTURE_CUSTOM_DIR" }
	if c := LoadPosture(env); c.CustomDir != "/x" {
		t.Fatalf("%+v", c)
	}
	if c := LoadPosture(func(string) (string, bool) { return "", false }); c.CustomDir != "" {
		t.Fatalf("%+v", c)
	}
}
