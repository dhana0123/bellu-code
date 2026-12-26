package session

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// attachmentMsg is a user message with one part per map. A map with
// "type": "file" makes a `file` part, any other an `attachment` part.
func attachmentMsg(id string, seq int64, parts ...map[string]string) wire.MessageWithParts {
	m := textMsg(id, "s1", "user", seq, "see the files")
	for i, d := range parts {
		typ := "attachment"
		if d["type"] == "file" {
			typ = "file"
		}
		raw, _ := json.Marshal(d)
		m.Parts = append(m.Parts, wire.Part{ID: id + "-a" + string(rune('0'+i)), MessageID: id, SessionID: "s1", Type: typ, Data: raw})
	}
	return m
}

func attachmentRig(t *testing.T) *rig {
	t.Helper()
	kb := base64.StdEncoding.EncodeToString(make([]byte, 1536))
	five := base64.StdEncoding.EncodeToString(make([]byte, 5))
	return newRig(t, 100, 24, attachmentMsg("m1", 1,
		map[string]string{"name": "before.png", "mime": "image/png", "data": kb},
		map[string]string{"name": "notes.pdf", "mime": "application/pdf", "type": "file"},
		map[string]string{"name": "after.png", "mime": "image/png", "data": five},
	))
}

func TestAttachmentAndFilePartsDrawAsChipRows(t *testing.T) {
	r := attachmentRig(t)
	r.want(t, "[image] before.png · image/png · 1.5 KB", "[file] notes.pdf · application/pdf", "[image] after.png · image/png · 5 B")
	r.wantNot(t, "no renderer")
}

func TestClickingAnImageAttachmentOpensTheGalleryAtThatItem(t *testing.T) {
	r := attachmentRig(t)
	x, y := noticeCell(t, r, "after.png")
	r.h.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	r.wantNot(t, "Media ")
	r.h.Send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	r.want(t, "Media 3/3", "after.png")
}

func TestClickingANonImageAttachmentOpensNothing(t *testing.T) {
	r := attachmentRig(t)
	x, y := noticeCell(t, r, "notes.pdf")
	r.h.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	r.h.Send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	r.wantNot(t, "Media ")
}

func TestDraggingFromAnAttachmentRowDoesNotOpenTheGallery(t *testing.T) {
	r := attachmentRig(t)
	x, y := noticeCell(t, r, "before.png")
	r.h.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	r.h.Send(tea.MouseMotionMsg{X: x + 5, Y: y, Button: tea.MouseLeft})
	r.h.Send(tea.MouseReleaseMsg{X: x + 5, Y: y, Button: tea.MouseLeft})
	if s := r.screen(); strings.Contains(s, "Media ") {
		t.Fatalf("a drag opened the gallery:\n%s", s)
	}
}
