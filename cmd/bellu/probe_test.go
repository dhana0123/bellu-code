package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A port that accepts connections and never answers, like an SSH tunnel whose
// far end is down, is not a Bellu server: the probe says so within its timeout
// instead of handing the caller an address that never responds.
func TestBelluAnswersSilentListenerIsNotAServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close() // hold the connection open, send nothing
		}
	}()
	start := time.Now()
	if belluAnswers("http://" + ln.Addr().String()) {
		t.Fatal("a silent listener counted as a Bellu server")
	}
	if d := time.Since(start); d > probeTimeout+time.Second {
		t.Fatalf("probe took %s", d)
	}
}

// A listener that accepts and closes at once (a tunnel with nothing behind it)
// is not a server either.
func TestBelluAnswersClosingListenerIsNotAServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	if belluAnswers("http://" + ln.Addr().String()) {
		t.Fatal("a closing listener counted as a Bellu server")
	}
}

func TestBelluAnswersRecognizesServers(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"info": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/info" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"version":"0.0.57"}`))
		},
		"password": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		},
	} {
		s := httptest.NewServer(h)
		if !belluAnswers(s.URL) {
			t.Errorf("%s: a Bellu server was not recognized", name)
		}
		s.Close()
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>not bellu</html>"))
	}))
	defer other.Close()
	if belluAnswers(other.URL) {
		t.Error("an HTML page counted as a Bellu server")
	}
}
