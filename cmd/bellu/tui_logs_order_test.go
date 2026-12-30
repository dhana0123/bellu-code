package main

import (
	"bytes"
	"testing"
)

// Requirement 20.51: records written while the alternate screen is active are
// written once, in order, on release, before any later record.
func TestLogHoldReleasesHeldRecordsInOrderOnce(t *testing.T) {
	var out bytes.Buffer
	h := &logHold{w: &out}
	h.Release() // no hold: nothing happens
	h.Hold()
	for _, s := range []string{"1\n", "2\n", "3\n"} {
		_, _ = h.Write([]byte(s))
	}
	if out.Len() != 0 {
		t.Fatalf("leaked while held: %q", out.String())
	}
	h.Release()
	_, _ = h.Write([]byte("4\n"))
	h.Release()
	if out.String() != "1\n2\n3\n4\n" {
		t.Fatalf("got %q", out.String())
	}
}
