package main

import (
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/bskg"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

func TestCVEClientSelection(t *testing.T) {
	hosted := bskg.New(bskg.Config{URL: "http://hosted", Key: "h"})
	intel, url, key := false, "", ""
	res := &vulnsource.Resolver{
		IntelValid: func() bool { return intel },
		GraphURL:   func() string { return url },
		GraphKey:   func() string { return key },
	}
	var got *bskg.Client
	calls := 0
	var s cveClientSel
	s.bindResolver(res) // before the target exists: no panic
	s.bindTarget(hosted, time.Second, func(c *bskg.Client) { got = c; calls++ })

	if got != hosted {
		t.Fatalf("basic with hosted default: got %p want hosted", got)
	}
	url, key = "https://own.example", "k"
	s.reapply()
	if got == hosted || got == nil {
		t.Fatalf("self_hosted must install an Own_Graph client, got %p", got)
	}
	s.setHosted(bskg.New(bskg.Config{URL: "http://other"}))
	if got == nil || got == hosted {
		t.Fatal("hosted key change must not replace the Own_Graph client")
	}
	own := got
	url = ""
	s.reapply()
	if got == own || got == hosted {
		// hosted was replaced by setHosted; it must be the newer hosted client
		t.Fatal("after Own_Graph removal the hosted client returns")
	}
	if calls < 4 {
		t.Fatalf("calls=%d", calls)
	}
	var nilSel *cveClientSel
	nilSel.reapply()
}
