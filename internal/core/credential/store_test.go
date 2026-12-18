package credential

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecretNeverPrints(t *testing.T) {
	s := Secret("sk-super-secret")
	j, _ := json.Marshal(struct{ K Secret }{s})
	outs := []string{
		s.String(), fmt.Sprintf("%v", s), fmt.Sprintf("%+v", s), fmt.Sprintf("%#v", s),
		fmt.Sprintf("%s", s), fmt.Sprintf("%q", s), fmt.Sprintf("%x", s), string(j),
		fmt.Sprint(Credential{Key: s}), fmt.Sprintf("%+v", &Credential{Key: s}),
	}
	for _, o := range outs {
		if strings.Contains(o, "super-secret") {
			t.Fatalf("secret leaked: %q", o)
		}
	}
	if string(j) != `{"K":"[redacted]"}` {
		t.Fatalf("json = %s", j)
	}
	if s.Reveal() != "sk-super-secret" {
		t.Fatal("Reveal lost the value")
	}
}

func TestStoreRoundTripAndModes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	st := Open(dir)
	if st.HasCredentials("openai") {
		t.Fatal("empty store reports credentials")
	}
	if err := st.Set("openai", Credential{Type: TypeKey, Key: "sk-1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.Set("anthropic", Credential{Type: TypeOAuth, Access: "a", Refresh: "r", Expires: 5}); err != nil {
		t.Fatal(err)
	}
	got, ok, err := Open(dir).Get("openai")
	if err != nil || !ok || got.Key.Reveal() != "sk-1" || got.Type != TypeKey {
		t.Fatalf("get = %+v %v %v", got, ok, err)
	}
	if !st.HasCredentials("anthropic") || st.HasCredentials("nope") {
		t.Fatal("HasCredentials wrong")
	}
	if fi, _ := os.Stat(st.Path()); fi.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", fi.Mode().Perm())
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Fatalf("temp files left behind: %v", ents)
	}
	if err := st.Delete("openai"); err != nil || st.HasCredentials("openai") {
		t.Fatalf("delete failed: %v", err)
	}
	if err := st.Delete("openai"); err != nil {
		t.Fatalf("second delete: %v", err)
	}
}

func TestCorruptFileErrorOmitsContent(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{"providers": sk-leak`), 0o600); err != nil {
		t.Fatal(err)
	}
	st := Open(dir)
	_, _, err := st.Get("x")
	if err == nil || strings.Contains(err.Error(), "sk-leak") {
		t.Fatalf("err = %v", err)
	}
	if st.HasCredentials("x") {
		t.Fatal("corrupt file reports credentials")
	}
}

// A key in a listed environment variable counts as a credential; a stored
// credential wins, and providers without listed variables see none.
func TestEnvFallback(t *testing.T) {
	s := Open(t.TempDir())
	env := map[string]string{"XAI_API_KEY": " xk ", "FIRST": ""}
	s.SetEnv(func(p string) []string {
		if p == "xai" {
			return []string{"FIRST", "XAI_API_KEY"}
		}
		return nil
	}, func(k string) string { return env[k] })
	c, ok, err := s.Get("xai")
	if err != nil || !ok || c.Key.Reveal() != "xk" || c.Type != TypeKey || c.Metadata["source"] != SourceEnv {
		t.Fatalf("env get: %v %v %+v", ok, err, c.Metadata)
	}
	if s.HasCredentials("openai") {
		t.Fatal("openai has no variables")
	}
	if err := s.Set("xai", Credential{Type: TypeKey, Key: "stored"}); err != nil {
		t.Fatal(err)
	}
	if c, _, _ := s.Get("xai"); c.Key.Reveal() != "stored" {
		t.Fatal("stored key must win over the environment")
	}
	env["XAI_API_KEY"] = ""
	if err := s.Delete("xai"); err != nil || s.HasCredentials("xai") {
		t.Fatalf("after delete: %v %v", err, s.HasCredentials("xai"))
	}
}
