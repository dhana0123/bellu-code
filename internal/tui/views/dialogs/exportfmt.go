package dialogs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Export formats.
const (
	ExportMarkdown = "markdown"
	ExportJSON     = "json"
)

// ExportOptions are the choices of the Export_Options Dialog (Requirement
// 21.73).
type ExportOptions struct {
	Format     string // ExportMarkdown or ExportJSON
	Thinking   bool   // include reasoning parts
	ToolDetail bool   // include tool parts with input and output
	Timestamps bool   // include times
}

// DefaultExportOptions are the options before the first export.
func DefaultExportOptions() ExportOptions {
	return ExportOptions{Format: ExportMarkdown, ToolDetail: true}
}

// Normalize returns o with an unknown format replaced by markdown.
func (o ExportOptions) Normalize() ExportOptions {
	if o.Format != ExportJSON {
		o.Format = ExportMarkdown
	}
	return o
}

// Ext returns the file extension of the format, with the dot.
func (o ExportOptions) Ext() string {
	if o.Normalize().Format == ExportJSON {
		return ".json"
	}
	return ".md"
}

// ExportData is the session export that GET /api/session/{id}/export returns,
// decoded.
type ExportData struct {
	Version  int
	Session  wire.SessionInfo
	Messages []wire.MessageWithParts
	Stats    json.RawMessage
}

// ExportRender renders an export with the chosen options. It is pure: the same
// data and options give the same bytes (Requirement 21.74).
func ExportRender(d ExportData, o ExportOptions) []byte {
	o = o.Normalize()
	if o.Format == ExportJSON {
		return renderExportJSON(d, o)
	}
	return renderExportMarkdown(d, o)
}

var timeKeys = map[string]bool{"time_created": true, "time_updated": true, "time_completed": true}

func keepPart(p wire.Part, o ExportOptions) bool {
	switch p.Type {
	case wire.PartReasoning:
		return o.Thinking
	case wire.PartTool:
		return o.ToolDetail
	}
	return true
}

func renderExportJSON(d ExportData, o ExportOptions) []byte {
	msgs := make([]wire.MessageWithParts, 0, len(d.Messages))
	for _, m := range d.Messages {
		kept := make([]wire.Part, 0, len(m.Parts))
		for _, p := range m.Parts {
			if keepPart(p, o) {
				kept = append(kept, p)
			}
		}
		msgs = append(msgs, wire.MessageWithParts{Message: m.Message, Parts: kept})
	}
	doc := struct {
		Version  int                     `json:"version"`
		Session  wire.SessionInfo        `json:"session"`
		Messages []wire.MessageWithParts `json:"messages"`
		Stats    json.RawMessage         `json:"stats,omitempty"`
	}{d.Version, d.Session, msgs, d.Stats}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil
	}
	if !o.Timestamps {
		generic = stripTimes(generic)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(generic); err != nil {
		return nil
	}
	return buf.Bytes()
}

func stripTimes(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if timeKeys[k] {
				delete(x, k)
				continue
			}
			x[k] = stripTimes(e)
		}
	case []any:
		for i := range x {
			x[i] = stripTimes(x[i])
		}
	}
	return v
}

func stamp(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format("2006-01-02 15:04:05 UTC")
}

func renderExportMarkdown(d ExportData, o ExportOptions) []byte {
	var b strings.Builder
	title := strings.TrimSpace(d.Session.Title)
	if title == "" {
		title = "Session " + d.Session.ID
	}
	fmt.Fprintf(&b, "# %s\n\n", title)
	if d.Session.ID != "" {
		fmt.Fprintf(&b, "**Session:** %s\n\n", d.Session.ID)
	}
	if o.Timestamps {
		if t := stamp(d.Session.TimeCreated); t != "" {
			fmt.Fprintf(&b, "**Created:** %s\n\n", t)
		}
		if t := stamp(d.Session.TimeUpdated); t != "" {
			fmt.Fprintf(&b, "**Updated:** %s\n\n", t)
		}
	}
	for _, m := range d.Messages {
		b.WriteString("---\n\n")
		role := "Assistant"
		if m.Message.Role == "user" {
			role = "User"
		}
		head := "## " + role
		if role == "Assistant" && m.Message.ModelID != "" {
			head += " (" + m.Message.ModelID + ")"
		}
		b.WriteString(head + "\n\n")
		if o.Timestamps {
			if t := stamp(m.Message.TimeCreated); t != "" {
				b.WriteString("_" + t + "_\n\n")
			}
		}
		for _, p := range m.Parts {
			if !keepPart(p, o) {
				continue
			}
			writeMarkdownPart(&b, p, o)
		}
	}
	return []byte(b.String())
}

func writeMarkdownPart(b *strings.Builder, p wire.Part, o ExportOptions) {
	switch p.Type {
	case wire.PartText:
		if t := strings.TrimSpace(p.Text()); t != "" {
			b.WriteString(t + "\n\n")
		}
	case wire.PartReasoning:
		t := strings.TrimSpace(p.Text())
		if t == "" {
			return
		}
		b.WriteString("_Thinking:_\n\n")
		for _, l := range strings.Split(t, "\n") {
			b.WriteString("> " + l + "\n")
		}
		b.WriteString("\n")
	case wire.PartTool:
		tp, ok := p.Tool()
		if !ok {
			return
		}
		fmt.Fprintf(b, "**Tool: %s** (%s)\n\n", tp.Tool, tp.Status)
		writeJSONBlock(b, "Input", tp.Input)
		writeJSONBlock(b, "Output", tp.Output)
		writeJSONBlock(b, "Error", tp.Error)
	}
}

func writeJSONBlock(b *strings.Builder, label string, raw json.RawMessage) {
	if len(raw) == 0 || string(raw) == "null" {
		return
	}
	var s string
	text := ""
	if json.Unmarshal(raw, &s) == nil {
		text = s
	} else {
		var pretty bytes.Buffer
		if json.Indent(&pretty, raw, "", "  ") != nil {
			text = string(raw)
		} else {
			text = pretty.String()
		}
	}
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return
	}
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	fmt.Fprintf(b, "%s:\n\n%s\n%s\n%s\n\n", label, fence, text, fence)
}
