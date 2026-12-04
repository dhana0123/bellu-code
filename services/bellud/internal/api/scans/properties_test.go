package scans

import (
	"encoding/json"
	"testing"

	"pgregory.net/rapid"

	"github.com/bellu/bellucode/services/bellud/internal/scanners/belluscan"
)

// Feature: bellu-scan, Property 48: Project scan request validation (handler part)
// **Validates: Requirements 33.3, 33.4, 33.5**
func TestPropertyProjectRequestValidation(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		fp := &fakeProjects{res: belluscan.Submission{ScanID: "ps_1"}}
		h := newHandlerWith(t, true, fp)
		var body string
		var want int
		switch rapid.IntRange(0, 4).Draw(rt, "class") {
		case 0: // not JSON
			body = "x" + rapid.StringMatching(`[a-z{}\[\]:,"]{0,20}`).Draw(rt, "junk")
			want = 400
		case 1: // missing directory
			b, _ := json.Marshal(map[string]any{"force": rapid.Bool().Draw(rt, "force")})
			body, want = string(b), 400
		case 2: // the service rejects the directory
			dir := rapid.String().Draw(rt, "dir")
			fp.err = &belluscan.InvalidDirectoryError{Msg: "rejected"}
			b, _ := json.Marshal(map[string]any{"directory": dir})
			body, want = string(b), 400
		default: // the service accepts it
			dir := "/" + rapid.StringMatching(`[a-z]{1,10}`).Draw(rt, "dir")
			b, _ := json.Marshal(map[string]any{"directory": dir, "force": rapid.Bool().Draw(rt, "force")})
			body, want = string(b), 202
		}
		if code, out := do(h, "POST", "/projects", body); code != want {
			rt.Fatalf("body %q = %d %v, want %d", body, code, out, want)
		}
		if want == 400 && fp.err == nil && fp.got != "" {
			rt.Fatalf("handler called Submit for a malformed request: %q", fp.got)
		}
	})
}
