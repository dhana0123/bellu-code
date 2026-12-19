package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/skill"
)

const skillMD = "---\nname: demo\ndescription: Demo skill\n---\nBody\n"

func skillServer(t *testing.T, digest string) *httptest.Server {
	t.Helper()
	sum := sha256.Sum256([]byte(skillMD))
	if digest == "" {
		digest = hex.EncodeToString(sum[:])
	}
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			_ = json.NewEncoder(w).Encode([]skill.IndexEntry{{Name: "demo", Description: "Demo skill", Version: "1.0.0",
				Files: []skill.IndexFile{{Path: "SKILL.md", URL: srv.URL + "/SKILL.md", SHA256: digest}}}})
		case "/SKILL.md":
			_, _ = w.Write([]byte(skillMD))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func skillEnv(t *testing.T, srv *httptest.Server) *env {
	e := newEnv(t)
	e.core.d.HTTPClient = srv.Client()
	return e
}

func TestSkillInstallSuccess(t *testing.T) {
	srv := skillServer(t, "")
	e := skillEnv(t, srv)
	idx := decode[DataList[SkillIndexEntry]](t, e.do("GET", "/api/skill/index?url="+srv.URL+"/index.json", ""))
	if len(idx.Data) != 1 || idx.Data[0].Installed {
		t.Fatalf("index = %+v", idx)
	}
	rec := e.do("POST", "/api/skill/install", `{"url":"`+srv.URL+`/index.json","name":"demo"}`)
	if rec.Code != 200 {
		t.Fatalf("install: %d %s", rec.Code, rec.Body)
	}
	if info := decode[skill.Info](t, rec); info.Name != "demo" || info.Source != skill.SourceCache {
		t.Fatalf("info = %+v", info)
	}
	idx = decode[DataList[SkillIndexEntry]](t, e.do("GET", "/api/skill/index?url="+srv.URL+"/index.json", ""))
	if !idx.Data[0].Installed {
		t.Fatalf("not installed: %+v", idx)
	}
	list := decode[skill.Result](t, e.do("GET", "/api/skill", ""))
	found := false
	for _, s := range list.Skills {
		found = found || (s.Name == "demo" && s.Source == skill.SourceCache)
	}
	if !found {
		t.Fatalf("skill.list = %+v", list)
	}
}

func TestSkillInstallDigestMismatch(t *testing.T) {
	srv := skillServer(t, strings.Repeat("0", 64))
	e := skillEnv(t, srv)
	rec := e.do("POST", "/api/skill/install", `{"url":"`+srv.URL+`/index.json","name":"demo"}`)
	if rec.Code != 400 {
		t.Fatalf("status %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(skill.CacheDir(e.dir), "demo")); !os.IsNotExist(err) {
		t.Fatalf("cache changed: %v", err)
	}
}

func TestSkillInstallErrors(t *testing.T) {
	srv := skillServer(t, "")
	e := skillEnv(t, srv)
	if rec := e.do("POST", "/api/skill/install", `{"url":"http://example.com/index.json","name":"demo"}`); rec.Code != 400 {
		t.Fatalf("non-https: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/skill/index?url=http://example.com/index.json", ""); rec.Code != 400 {
		t.Fatalf("index non-https: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/skill/install", `{"url":"`+srv.URL+`/index.json","name":"nope"}`); rec.Code != 404 {
		t.Fatalf("unknown name: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/skill/index?url="+srv.URL+"/missing.json", ""); rec.Code != 502 {
		t.Fatalf("bad status: %d %s", rec.Code, rec.Body)
	}
	srv.Close()
	if rec := e.do("POST", "/api/skill/install", `{"url":"`+srv.URL+`/index.json","name":"demo"}`); rec.Code != 502 {
		t.Fatalf("network: %d %s", rec.Code, rec.Body)
	}
}
