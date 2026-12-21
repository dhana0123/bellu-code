package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	catalogdata "github.com/dhana0123/bellu-code/catalog"
	"github.com/dhana0123/bellu-code/internal/core/catalog"
)

func serve(t *testing.T, status int, body []byte) string {
	t.Helper()
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(hs.Close)
	return hs.URL
}

func TestEncodeRoundTripsAndIsStable(t *testing.T) {
	snap, err := catalog.Bundled()
	if err != nil {
		t.Fatal(err)
	}
	out := Encode(snap)
	again, err := catalog.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(snap, again) {
		t.Fatal("encoded catalog does not parse back to the same snapshot")
	}
	for i := 0; i < 5; i++ {
		if !bytes.Equal(Encode(again), out) {
			t.Fatal("encoding is not deterministic")
		}
	}
	if !bytes.HasSuffix(out, []byte("}\n")) || bytes.HasSuffix(out, []byte("\n\n")) {
		t.Fatal("want exactly one trailing newline")
	}
	// The model lines use the bundled file's layout.
	line := `"cost": { "input": 3, "output": 15, "cache_read": 0.3, "cache_write": 3.75 }`
	if !bytes.Contains(out, []byte(line)) || !bytes.Contains(catalogdata.Snapshot, []byte(line)) {
		t.Fatalf("layout differs from the bundled file:\n%s", out)
	}
}

func TestEncodeSortsIDs(t *testing.T) {
	body := `{"providers":{"zeta":{"models":{"b":{"limit":{"context":1,"output":1}},"a":{"limit":{"context":1,"output":1}}}},` +
		`"alpha":{"name":"Alpha","models":{"x":{"name":"X","limit":{"context":2,"output":1}}}}}}`
	snap, err := catalog.Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	out := string(Encode(snap))
	if !(strings.Index(out, `"alpha"`) < strings.Index(out, `"zeta"`) && strings.Index(out, `"a": {`) < strings.Index(out, `"b": {`)) {
		t.Fatalf("ids not sorted:\n%s", out)
	}
}

func TestSnapshotWritesFetchedCatalog(t *testing.T) {
	src := serve(t, http.StatusOK, catalogdata.Snapshot)
	out := filepath.Join(t.TempDir(), "models.json")
	var stderr bytes.Buffer
	if code := run(context.Background(), []string{"-url", src, "-o", out}, func(string) string { return "" }, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := catalog.Bundled()
	if !bytes.Equal(got, Encode(want)) {
		t.Fatal("written file differs from the encoded fetch")
	}
	// The URL also comes from the environment.
	out2 := filepath.Join(t.TempDir(), "models.json")
	env := func(k string) string {
		if k == "BELLU_CATALOG_URL" {
			return src
		}
		return ""
	}
	if code := run(context.Background(), []string{"-o", out2}, env, &stderr); code != 0 {
		t.Fatalf("env URL: exit %d: %s", code, stderr.String())
	}
	got2, _ := os.ReadFile(out2)
	if !bytes.Equal(got, got2) {
		t.Fatal("two runs gave different bytes")
	}
}

func TestSnapshotFailureLeavesFileUntouched(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "models.json")
	orig := []byte("original\n")
	if err := os.WriteFile(out, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"no source":    "",
		"bad content":  serve(t, http.StatusOK, []byte(`{"providers":{}}`)),
		"server error": serve(t, http.StatusInternalServerError, catalogdata.Snapshot),
	}
	for name, src := range cases {
		if _, err := snapshot(context.Background(), nil, src, out, nil); err == nil {
			t.Errorf("%s: want an error", name)
		}
		got, _ := os.ReadFile(out)
		if !bytes.Equal(got, orig) {
			t.Errorf("%s: output file changed", name)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}
