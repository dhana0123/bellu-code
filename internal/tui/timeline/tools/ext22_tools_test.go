package tools

// Tests of task 23.3 (Requirements 22.28, 22.29, 22.37 to 22.41): the pending
// permission marker on running tool rows, the previews of tool images and the
// click markers of codemode rows.

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
	"pgregory.net/rapid"
)

func pngB64(t testing.TB, c color.RGBA) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func imagePart(t testing.TB, id string, n int) wire.Part {
	t.Helper()
	var atts []any
	for i := 0; i < n; i++ {
		atts = append(atts, map[string]any{"mime": "image/png", "name": "shot.png",
			"url": "data:image/png;base64," + pngB64(t, color.RGBA{uint8(40 * (i + 1)), 90, 200, 255})})
	}
	return toolPart(id, "read", "completed", map[string]any{"filePath": "a.png"}, map[string]any{"attachments": atts})
}

func running(id, tool string, in map[string]any) wire.Part {
	p := toolPart(id, tool, "running", in, nil)
	p.SessionID = "s1"
	return p
}

func TestPendingToolPicksTheEarliestRunningMatch(t *testing.T) {
	parts := []wire.Part{
		toolPart("done", "shell", "completed", map[string]any{"command": "ls"}, nil),
		running("a", "shell", map[string]any{"command": "go test"}),
		running("b", "shell", map[string]any{"command": "ls"}),
		running("c", "shell", map[string]any{"command": "ls"}),
		running("d", "edit", map[string]any{"filePath": "ls"}),
	}
	reqs := []wire.PermissionRequest{
		{ID: "r1", SessionID: "s1", Tool: "shell", Target: "ls"},
		{ID: "r2", SessionID: "s1", Tool: "shell", Target: "ls"},
		{ID: "r3", SessionID: "s1", Tool: "shell", Target: "ls"},
		{ID: "r4", SessionID: "other", Tool: "edit", Target: "ls"},
		{ID: "r5", SessionID: "s1", Tool: "shell", Target: ""},
	}
	got := PendingTool(reqs, parts)
	want := []int{2, 3, -1, -1, -1}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("request %d marks %d, want %d (all %v)", i, got[i], want[i], got)
		}
	}
}

func TestPendingToolReadsInputKeptAsText(t *testing.T) {
	p := wire.Part{ID: "x", SessionID: "s1", Type: wire.PartTool,
		Data: []byte(`{"tool":"shell","status":"running","input":"{\"command\":\"make build\"}"}`)}
	got := PendingTool([]wire.PermissionRequest{{SessionID: "s1", Tool: "shell", Target: "make build"}}, []wire.Part{p})
	if got[0] != 0 {
		t.Fatalf("got %v", got)
	}
}

// Feature: bellu-code-tui, Property 91: A pending permission marks at most one running tool row
// **Validates: Requirements 22.37, 22.38**
func TestPropPendingToolMarksAtMostOneRunningRow(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		tools := []string{"shell", "edit", "read"}
		targets := []string{"a", "b", "c"}
		sessions := []string{"s1", "s2"}
		statuses := []string{"pending", "running", "completed", "error"}
		n := rapid.IntRange(0, 8).Draw(t, "parts")
		var parts []wire.Part
		for i := 0; i < n; i++ {
			p := toolPart("p"+string(rune('a'+i)), rapid.SampledFrom(tools).Draw(t, "tool"), rapid.SampledFrom(statuses).Draw(t, "status"),
				map[string]any{"target": rapid.SampledFrom(targets).Draw(t, "target")}, nil)
			p.SessionID = rapid.SampledFrom(sessions).Draw(t, "ps")
			parts = append(parts, p)
		}
		m := rapid.IntRange(0, 6).Draw(t, "requests")
		var reqs []wire.PermissionRequest
		for i := 0; i < m; i++ {
			reqs = append(reqs, wire.PermissionRequest{ID: "r", SessionID: rapid.SampledFrom(sessions).Draw(t, "rs"),
				Tool: rapid.SampledFrom(tools).Draw(t, "rt"), Target: rapid.SampledFrom(targets).Draw(t, "rg")})
		}
		got := PendingTool(reqs, parts)
		if len(got) != len(reqs) {
			t.Fatalf("%d results for %d requests", len(got), len(reqs))
		}
		seen := map[int]bool{}
		for i, idx := range got {
			if idx < 0 {
				continue
			}
			if seen[idx] {
				t.Fatalf("part %d is marked twice", idx)
			}
			seen[idx] = true
			v, _ := ViewOf(parts[idx])
			if v.Status != "running" || v.Tool != reqs[i].Tool || parts[idx].SessionID != reqs[i].SessionID {
				t.Fatalf("request %+v marks the wrong part %+v", reqs[i], v)
			}
			for j := 0; j < idx; j++ { // earliest: no earlier part fits and is free
				vj, _ := ViewOf(parts[j])
				if vj.Status == "running" && vj.Tool == reqs[i].Tool && parts[j].SessionID == reqs[i].SessionID &&
					inputHolds(parts[j], reqs[i].Target) && !takenBefore(got, i, j) {
					t.Fatalf("part %d is earlier than %d and free", j, idx)
				}
			}
		}
		if len(reqs) == 0 {
			return
		}
		if none := PendingTool(nil, parts); len(none) != 0 {
			t.Fatalf("no request marks %v", none)
		}
	})
}

func takenBefore(got []int, upTo, part int) bool {
	for i := 0; i < upTo; i++ {
		if got[i] == part {
			return true
		}
	}
	return false
}

func permState(session string, reqs ...wire.PermissionRequest) *store.State {
	st := store.NewState()
	st.Prompts.Permissions = reqs
	st.Route = store.Route{Kind: store.RouteSession, SessionID: session}
	return &st
}

func rowsFor(parts []wire.Part, st *store.State) []timeline.Row {
	msg := &store.MessageState{Meta: wire.Message{ID: "m1", SessionID: "s1", Role: "assistant"}}
	for _, p := range parts {
		p.MessageID = "m1"
		msg.Parts = append(msg.Parts, store.PartState{Part: p})
	}
	return timeline.BuildRows([]*store.MessageState{msg}, timeline.RowOpts{SessionID: "s1", State: st})
}

func TestPendingPermissionMarksTheRowAndClearsOnReply(t *testing.T) {
	p := running("run1", "shell", map[string]any{"command": "rm -rf build"})
	req := wire.PermissionRequest{ID: "r1", SessionID: "s1", Tool: "shell", Target: "rm -rf build"}
	t.Cleanup(func() { setPending("s1", nil) })

	pend := rowsFor([]wire.Part{p}, permState("s1", req))
	if len(pend) != 1 || !PermissionPending("run1") {
		t.Fatalf("rows %d, pending %v", len(pend), PermissionPending("run1"))
	}
	v, _ := ViewOf(p)
	head := Header(v, RenderCtx{Width: 80, Profile: plainProfile})
	if !strings.HasPrefix(head, "? ") || strings.Contains(head, render.SpinnerFrame(0)) {
		t.Fatalf("header %q", head)
	}
	cur := rowsFor([]wire.Part{p}, permState("s1")) // the request was replied
	if PermissionPending("run1") {
		t.Fatal("the mark stays after the reply")
	}
	if pend[0].Version == cur[0].Version {
		t.Fatalf("the row version %d does not change with the mark", pend[0].Version)
	}
	if h := Header(v, RenderCtx{Width: 80, Profile: plainProfile}); !strings.HasPrefix(h, render.SpinnerFrame(0)) {
		t.Fatalf("header after reply %q", h)
	}
}

func TestPendingHeaderUsesTheWarningToken(t *testing.T) {
	setPending("s9", map[string]bool{"w1": true})
	t.Cleanup(func() { setPending("s9", nil) })
	p := running("w1", "shell", map[string]any{"command": "x"})
	v, _ := ViewOf(p)
	head := Header(v, RenderCtx{Width: 80, Profile: colorProfile(t)})
	warn := tokenSGR(colorProfile(t), "warning")
	if warn == "" || !strings.Contains(head, "\x1b["+warn+"m? ") {
		t.Fatalf("header %q does not use the warning token %q", head, warn)
	}
}

func TestToolImagesFindsDataAddressesAndBase64(t *testing.T) {
	b64 := pngB64(t, color.RGBA{1, 2, 3, 255})
	p := toolPart("t1", "read", "completed", map[string]any{"x": "data:image/png;base64," + b64}, map[string]any{
		"output":   map[string]any{"attachments": []any{map[string]any{"mime": "image/png", "data": b64}}},
		"metadata": map[string]any{"image": "data:image/png;base64," + pngB64(t, color.RGBA{9, 9, 9, 255})},
	})
	imgs := ToolImages(p)
	if len(imgs) != 2 {
		t.Fatalf("got %d images", len(imgs))
	}
	for i, im := range imgs {
		if _, err := render.Decode(im.Data); err != nil {
			t.Errorf("image %d does not decode: %v", i, err)
		}
	}
}

func TestToolImagesNoneForPlainAndOtherParts(t *testing.T) {
	if n := ToolImages(toolPart("t", "read", "completed", map[string]any{}, map[string]any{"output": "hello"})); n != nil {
		t.Fatalf("got %v", n)
	}
	if n := ToolImages(wire.Part{Type: "text", Data: []byte(`{"text":"data:image/png;base64,AAAA"}`)}); n != nil {
		t.Fatalf("a text part gave %v", n)
	}
	broken := toolPart("t", "read", "completed", map[string]any{}, map[string]any{"attachments": []any{
		map[string]any{"mime": "image/png", "url": "data:image/png;base64,@@@@"}}})
	imgs := ToolImages(broken)
	if len(imgs) != 1 || imgs[0].Data != nil {
		t.Fatalf("broken body: %+v", imgs)
	}
}

func TestPreviewHeight(t *testing.T) {
	for in, want := range map[int]int{0: 4, 20: 5, 24: 6, 32: 8, 100: 8} {
		if got := PreviewHeight(in); got != want {
			t.Errorf("PreviewHeight(%d) = %d, want %d", in, got, want)
		}
	}
}

func imgs(t testing.TB, n int) []ToolImage {
	t.Helper()
	return ToolImages(imagePart(t, "p", n))
}

func TestPreviewsShowThreeBoxesAndTheRestCount(t *testing.T) {
	lines := Previews("p", imgs(t, 5), 120, 4, colorProfile(t))
	if len(lines) != 4 {
		t.Fatalf("%d rows", len(lines))
	}
	for i, l := range lines {
		if w := render.Width(l); w > 120 {
			t.Errorf("row %d is %d cells wide", i, w)
		}
		if n := len(Marks(l)); n != 4 {
			t.Errorf("row %d has %d markers, want 3 boxes and the end", i, n)
		}
	}
	if !strings.Contains(stripANSI(strings.Join(lines, "\n")), "+2 more") {
		t.Fatalf("no +2 more in %q", lines)
	}
	if got := strings.Count(strings.Join(lines, ""), "▀"); got == 0 {
		t.Fatal("no half blocks drawn")
	}
}

func TestPreviewsNoMoreMarkerForThreeOrFewer(t *testing.T) {
	lines := Previews("p", imgs(t, 3), 120, 4, colorProfile(t))
	if strings.Contains(stripANSI(strings.Join(lines, "")), "more") {
		t.Fatalf("got %q", lines)
	}
}

func TestPreviewsBoxIsTwiceAsWideAsTall(t *testing.T) {
	for _, h := range []int{4, 6, 8} {
		lines := Previews("p", imgs(t, 1), 200, h, colorProfile(t))
		if len(lines) != h {
			t.Fatalf("h=%d: %d rows", h, len(lines))
		}
		if w := render.Width(lines[0]); w != 2*h {
			t.Errorf("h=%d: box is %d cells wide", h, w)
		}
	}
}

func TestPreviewsFitNarrowWidths(t *testing.T) {
	for _, w := range []int{1, 2, 7, 9, 20, 30, 45} {
		for _, l := range Previews("p", imgs(t, 6), w, 8, colorProfile(t)) {
			if got := render.Width(l); got > w {
				t.Fatalf("width %d: row is %d cells", w, got)
			}
		}
	}
}

func TestPreviewShowsNoPreviewForUndecodableImage(t *testing.T) {
	bad := []ToolImage{{Name: "x", Mime: "image/png", Data: []byte("not an image")}, {Name: "y", Mime: "image/png"}}
	got := stripANSI(strings.Join(Previews("p", bad, 80, 6, colorProfile(t)), "\n"))
	if strings.Count(got, "No preview") != 2 {
		t.Fatalf("got %q", got)
	}
	narrow := stripANSI(strings.Join(Previews("p", bad[:1], 80, 4, colorProfile(t)), "\n"))
	if !strings.Contains(narrow, "No") || !strings.Contains(narrow, "preview") {
		t.Fatalf("narrow box %q", narrow)
	}
}

func TestPreviewsWithoutColorAreText(t *testing.T) {
	got := strings.Join(Previews("p", imgs(t, 1), 80, 8, plainProfile), "\n")
	if strings.Contains(got, "▀") || !strings.Contains(strings.Join(strings.Fields(stripANSI(got)), " "), "[image shot.png 8x8]") {
		t.Fatalf("got %q", got)
	}
}

func TestMarkersAreInvisibleAndRoundTrip(t *testing.T) {
	line := "ab" + Marker(MarkImage, 2, "part-1") + "cd" + Marker(markEnd, 0, "part-1")
	if render.Width(line) != 4 {
		t.Fatalf("width %d", render.Width(line))
	}
	if got := stripANSI(line); got != "abcd" {
		t.Fatalf("stripped %q", got)
	}
	ms := Marks(line)
	if len(ms) != 2 || ms[0].Kind != MarkImage || ms[0].N != 2 || ms[0].Hash != PartHash("part-1") || ms[0].Col != 2 || ms[1].Kind != markEnd || ms[1].Col != 4 {
		t.Fatalf("marks %+v", ms)
	}
	if m, ok := ClickedMark(line, 3); !ok || m.Kind != MarkImage {
		t.Fatalf("click at 3: %+v %v", m, ok)
	}
	if _, ok := ClickedMark(line, 4); ok {
		t.Fatal("a click after the end hits")
	}
	if _, ok := ClickedMark(line, 1); ok {
		t.Fatal("a click before the start hits")
	}
}

func rowCtx(t testing.TB, w int) timeline.RowRenderCtx {
	return timeline.RowRenderCtx{Width: w, Profile: colorProfile(t)}
}

func colorProfile(t testing.TB) theme.Profile {
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	return theme.Profile{Theme: th, Mode: theme.Dark, Depth: theme.Truecolor}
}

func TestCodemodeRowHeaderCarriesAClickMarker(t *testing.T) {
	p := toolPart("cm1", "codemode", "completed", map[string]any{"code": "1+1"}, map[string]any{"output": "2"})
	row := timeline.Row{Kind: timeline.RowTool, ID: "m:cm1", Tool: "codemode", Parts: []wire.Part{p}}
	v, _ := ViewOf(p)
	lines := decorateToolRow(row, rowCtx(t, 80), Render(v, RenderCtx{Width: 80, Profile: plainProfile}))
	m, ok := ClickedMark(lines[0], 1)
	if !ok || m.Kind != MarkHeader || m.Hash != PartHash("cm1") {
		t.Fatalf("mark %+v %v in %q", m, ok, lines[0])
	}
	if got := stripANSI(lines[0]); got != Render(v, RenderCtx{Width: 80, Profile: plainProfile})[0] {
		t.Fatalf("the marker changes the text: %q", got)
	}
	other := row
	other.Tool = "shell"
	if l := decorateToolRow(other, rowCtx(t, 80), []string{"x"}); l[0] != "x" {
		t.Fatalf("a shell row changed: %q", l)
	}
}

func TestImagePreviewPassFollowsThePreference(t *testing.T) {
	p := imagePart(t, "img1", 4)
	p.SessionID = "s1"
	st := permState("s1")
	st.Size = store.Size{Width: 100, Height: 40}
	on := rowsFor([]wire.Part{p}, st)
	ext, ok := on[0].Ext.(toolRowExt)
	if !ok || ext.H != 8 {
		t.Fatalf("ext %+v", on[0].Ext)
	}
	lines := decorateToolRow(on[0], rowCtx(t, 100), []string{"✓ read a.png"})
	if len(lines) != 1+8 {
		t.Fatalf("%d lines, want the row and 8 preview rows", len(lines))
	}
	if !strings.Contains(stripANSI(strings.Join(lines, "\n")), "+1 more") {
		t.Fatal("no +1 more")
	}

	st.Prefs.Ext = map[string]any{prefs.KeyImagePreview: false}
	off := rowsFor([]wire.Part{p}, st)
	if off[0].Ext != nil {
		t.Fatalf("ext with previews off: %+v", off[0].Ext)
	}
	if got := decorateToolRow(off[0], rowCtx(t, 100), []string{"✓ read a.png"}); len(got) != 1 {
		t.Fatalf("%d lines with previews off", len(got))
	}
	if on[0].Version == off[0].Version {
		t.Fatal("the preference does not change the row version")
	}
}

func TestToolRowWithoutImagesIsUntouchedByThePass(t *testing.T) {
	p := toolPart("plain", "read", "completed", map[string]any{"filePath": "a"}, map[string]any{"output": "text"})
	rows := rowsFor([]wire.Part{p}, permState("s1"))
	if rows[0].Ext != nil {
		t.Fatalf("ext %+v", rows[0].Ext)
	}
	if got := decorateToolRow(rows[0], rowCtx(t, 80), []string{"a"}); len(got) != 1 || got[0] != "a" {
		t.Fatalf("got %q", got)
	}
}

func TestVersionTagsNeverCollide(t *testing.T) {
	seen := map[int][2]int{}
	for v := 0; v < 300; v++ {
		for _, tag := range []int{0, tagPending, 4 << tagShift, 8 << tagShift, 4<<tagShift | tagPending, 8<<tagShift | tagPending} {
			n := tagged(v, tag)
			if o, dup := seen[n]; dup {
				t.Fatalf("(%d,%d) and %v give %d", v, tag, o, n)
			}
			seen[n] = [2]int{v, tag}
		}
	}
}

func TestToolImageDialogOpensAtTheClickedImage(t *testing.T) {
	p := imagePart(t, "img9", 3)
	p.MessageID = "m1"
	st := store.NewState()
	st.Sessions["s1"] = &store.SessionState{Messages: map[string]*store.MessageState{
		"m1": {Meta: wire.Message{ID: "m1"}, Parts: []store.PartState{{Part: p}}},
	}}
	e := toolImageDialog(dialogs.Env{State: st}, store.DialogState{Kind: KindToolImage, Args: map[string]string{
		"session_id": "s1", "message_id": "m1", "part_id": "img9", "index": "2"}})
	if e == nil {
		t.Fatal("no dialog")
	}
	got := e.Dialog.Render(60, 12)[0]
	if !strings.Contains(got, "Image 3/3 shot.png") {
		t.Fatalf("title %q", got)
	}
	if toolImageDialog(dialogs.Env{State: st}, store.DialogState{Args: map[string]string{"session_id": "gone"}}) != nil {
		t.Fatal("a missing session gave a dialog")
	}
}

func TestCodemodeDialogStateReadsInputOutputAndDuration(t *testing.T) {
	p := toolPart("cm", "codemode", "error", map[string]any{"code": "boom()"}, map[string]any{"error": "ReferenceError", "output": "partial"})
	p.TimeCreated, p.TimeUpdated = 1000, 3500
	d, ok := CodemodeDialog(p)
	if !ok || d.Kind != dialogs.KindCodeMode {
		t.Fatalf("%+v %v", d, ok)
	}
	want := map[string]string{"code": "boom()", "output": "ReferenceError", "failed": "1", "status": "error", "duration_ms": "2500"}
	for k, v := range want {
		if d.Args[k] != v {
			t.Errorf("%s = %q, want %q", k, d.Args[k], v)
		}
	}
	if _, ok := CodemodeDialog(toolPart("x", "shell", "completed", map[string]any{}, nil)); ok {
		t.Fatal("a shell part gave a code-mode dialog")
	}
}
