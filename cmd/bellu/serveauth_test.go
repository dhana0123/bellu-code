package main

import (
	"net/http/httptest"
	"testing"
)

func TestNewAuthenticatorOpenWithoutPassword(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/x", nil)
	if !newAuthenticator("").Authorize(r) {
		t.Fatal("loopback server without password must be open")
	}
	a := newAuthenticator("pw")
	if a.Authorize(r) {
		t.Fatal("password set: request without credentials must be rejected")
	}
	r.SetBasicAuth("bellucode", "pw")
	if !a.Authorize(r) {
		t.Fatal("valid credentials rejected")
	}
}
