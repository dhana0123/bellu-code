package httpapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

func TestOpenAPIServedBytesEqualCommittedFile(t *testing.T) {
	want, err := os.ReadFile("../../../api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	MountOpenAPI(mux, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/openapi.json", nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status %d type %q", w.Code, w.Header().Get("Content-Type"))
	}
	if !bytes.Equal(w.Body.Bytes(), want) {
		t.Fatal("served document differs from api/openapi.json")
	}
}

func TestEventPayloadsCoverEveryType(t *testing.T) {
	p := EventPayloads()
	for _, typ := range event.AllTypes {
		if p[typ] == nil {
			t.Errorf("no payload for %s", typ)
		}
	}
	if len(p) != len(event.AllTypes) {
		t.Errorf("%d payloads for %d types", len(p), len(event.AllTypes))
	}
}
