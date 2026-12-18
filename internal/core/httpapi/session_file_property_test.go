package httpapi

import (
	"bytes"
	"testing"

	"pgregory.net/rapid"
)

// Feature: chat-timeline-parity, Property 13: Session file read never returns
// bytes outside the limit, and binary detection is a NUL check on the prefix.
//
// Validates: Requirements 11.9, 11.10
func TestSessionFileLimitAndBinaryProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		// As in production, the sniff window is smaller than the limit.
		limit := rapid.IntRange(2, 64).Draw(t, "limit")
		sniff := rapid.IntRange(1, limit-1).Draw(t, "sniff")
		// Mostly NUL-free bytes so both binary and text cases occur often.
		b := rapid.OneOf(rapid.Just(byte(0)), rapid.Byte(), rapid.ByteRange('a', 'z'), rapid.ByteRange('a', 'z'))
		file := rapid.SliceOfN(b, 0, 3*limit+sniff).Draw(t, "file")

		// The handler reads at most limit+1 bytes.
		read := file[:min(len(file), limit+1)]
		out := classifySessionFile(read, int64(len(file)), limit, sniff)

		wantBinary := bytes.IndexByte(file[:min(len(file), sniff)], 0) >= 0
		if out.Binary != wantBinary {
			t.Fatalf("binary=%v want %v", out.Binary, wantBinary)
		}
		if len(out.Content) > limit {
			t.Fatalf("content length %d exceeds limit %d", len(out.Content), limit)
		}
		if out.Size != int64(len(file)) {
			t.Fatalf("size=%d want %d", out.Size, len(file))
		}
		if out.Binary {
			if out.Content != "" || out.Truncated {
				t.Fatalf("binary file returned content or truncated: %+v", out)
			}
			return
		}
		if out.Truncated != (len(file) > limit) {
			t.Fatalf("truncated=%v for size %d limit %d", out.Truncated, len(file), limit)
		}
		if !bytes.HasPrefix(file, []byte(out.Content)) {
			t.Fatal("content is not a prefix of the file")
		}
		if out.Truncated && len(out.Content) != limit {
			t.Fatalf("truncated content length %d want %d", len(out.Content), limit)
		}
		if !out.Truncated && len(out.Content) != len(file) {
			t.Fatal("untruncated content is not the whole file")
		}
	})
}
