package agent

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// MaxInlineBytes is the most text content that InlineText sends to the model.
const MaxInlineBytes = 200 * 1024

// Attachment kinds of AttachmentData.
const (
	AttachmentText  = "text"
	AttachmentImage = "image"
)

// AttachmentData is the JSON data of a session.PartAttachment part. The web
// app reads name, mime, url and data (see parts.ts); kind, path, upload_id
// and text are the server's.
type AttachmentData struct {
	Name string `json:"name"`
	Mime string `json:"mime,omitempty"`
	// Kind is AttachmentText or AttachmentImage; empty for a legacy
	// attachment, which reaches the model as a name only.
	Kind string `json:"kind,omitempty"`
	// Path is the file on disk and UploadID the id of an uploaded file.
	Path     string `json:"path,omitempty"`
	UploadID string `json:"upload_id,omitempty"`
	// Text is the inline content of a text attachment, read at submit time.
	Text string `json:"text,omitempty"`
	URL  string `json:"url,omitempty"`
	// Data is base64 image content when it is stored inline.
	Data string `json:"data,omitempty"`
}

// SkillBody is a skill named by a prompt.
type SkillBody struct {
	Name string
	Body string
}

// ComposePrompt returns the user text that is stored for a prompt: the typed
// text, then each named skill as a delimited section, then one delegation
// hint line per named agent.
func ComposePrompt(text string, skills []SkillBody, agents []string) string {
	var b strings.Builder
	b.WriteString(text)
	for _, s := range skills {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "<<< skill: %s >>>\n%s\n<<< end skill: %s >>>", s.Name, s.Body, s.Name)
	}
	for _, a := range agents {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "Consider delegating part of this work to the %q subagent when it fits.", a)
	}
	return b.String()
}

// InlineText renders text content for the model as a fenced block headed by
// the file name. Content longer than MaxInlineBytes is cut there (at a
// character boundary) and a notice of the cut follows the block.
func InlineText(name, content string) string {
	cut := ""
	if len(content) > MaxInlineBytes {
		n := MaxInlineBytes
		for n > 0 && !utf8.RuneStart(content[n]) {
			n--
		}
		cut = fmt.Sprintf("[content cut at 200 KiB; %d bytes omitted]", len(content)-n)
		content = content[:n]
	}
	fence := "```"
	for strings.Contains(content, fence) {
		fence += "`"
	}
	out := name + ":\n" + fence + "\n" + content + "\n" + fence
	if cut != "" {
		out += "\n" + cut
	}
	return out
}
