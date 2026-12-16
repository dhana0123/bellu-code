package sandbox

import (
	"errors"
	"strings"
	"testing"
)

func yes(string) bool { return true }

func TestSelectEgress(t *testing.T) {
	okProbe := func(string) error { return nil }
	badProbe := func(string) error { return errors.New("sandbox_apply: Operation not permitted") }
	cases := []struct {
		name string
		p    Platform
		want EgressMode
		why  string
	}{
		{"linux", Platform{GOOS: "linux"}, EgressNetns, ""},
		{"darwin ok", Platform{GOOS: "darwin", Executable: yes, Probe: okProbe}, EgressSeatbelt, ""},
		{"darwin missing", Platform{GOOS: "darwin", Executable: func(string) bool { return false }, Probe: okProbe}, EgressNone, "not found"},
		{"darwin unusable", Platform{GOOS: "darwin", Executable: yes, Probe: badProbe}, EgressNone, "unusable"},
		{"darwin no probe", Platform{GOOS: "darwin", Executable: yes}, EgressNone, "not probed"},
		{"windows", Platform{GOOS: "windows", Executable: yes, Probe: okProbe}, EgressNone, "Windows"},
		{"freebsd", Platform{GOOS: "freebsd"}, EgressNone, "freebsd"},
	}
	for _, c := range cases {
		got, why := SelectEgress(c.p)
		if got != c.want || !strings.Contains(why, c.why) {
			t.Errorf("%s: got %s %q, want %s containing %q", c.name, got, why, c.want, c.why)
		}
	}
}

func TestSeatbeltProfile(t *testing.T) {
	p, err := SeatbeltProfile("/data/run/egress-1.sock")
	if err != nil {
		t.Fatal(err)
	}
	deny := strings.Index(p, "(deny network*)")
	allow := strings.Index(p, `(allow network-outbound (remote unix-socket (path-literal "/data/run/egress-1.sock")))`)
	if deny < 0 || allow < deny {
		t.Fatalf("deny must precede the socket allow:\n%s", p)
	}
	if strings.Count(p, "allow network") != 1 {
		t.Fatalf("only the socket may be allowed:\n%s", p)
	}
	none, err := SeatbeltProfile("")
	if err != nil || strings.Contains(none, "allow network") || !strings.Contains(none, "(deny network*)") {
		t.Fatalf("no-proxy profile must deny all network: %q %v", none, err)
	}
}

func TestSeatbeltProfileRejectsHostilePaths(t *testing.T) {
	for _, s := range []string{"rel.sock", "/a\"b)(allow network*)(\"", "/a\\b", "/a\nb", "/a\x00b"} {
		if _, err := SeatbeltProfile(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestSeatbeltCommandArgs(t *testing.T) {
	a, err := seatbeltCommandArgs("/r/s.sock", "/bin/bellu-scan", []string{"scan", "--", "/t"})
	if err != nil {
		t.Fatal(err)
	}
	if a[0] != "-p" || a[2] != "--" || a[3] != "/bin/bellu-scan" || a[len(a)-1] != "/t" {
		t.Fatalf("unexpected argv %q", a)
	}
}
