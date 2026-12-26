package composer

import (
	"context"
	"strings"
)

// Mention is a resolved @ target sent with a prompt.
type Mention struct {
	Kind string // "file" or "agent"
	Name string
}

// Attachment is an uploaded file sent with a prompt.
type Attachment struct {
	Name string
	Ref  string
	Mime string
}

// PromptRequest is the content of a prompt. Text has paste chips expanded.
type PromptRequest struct {
	Text        string
	Mentions    []Mention
	Attachments []Attachment
}

// Core is the part of the Core client the Composer submits through.
type Core interface {
	Prompt(ctx context.Context, req PromptRequest) error
	Shell(ctx context.Context, command string) error
	Command(ctx context.Context, name, args string) error
}

// Action says what a submission did.
type Action int

const (
	ActionNone Action = iota // nothing was sent
	ActionPrompt
	ActionShell
	ActionCommand
)

// Outcome is the result of Submit.
type Outcome struct {
	Action Action
	// Err is the failure reported by the Core; the input is left intact when set.
	Err error
}

// ParseSlash splits "/name args" and reports whether text starts with a slash command.
func ParseSlash(text string) (name, args string, ok bool) {
	if !strings.HasPrefix(text, "/") {
		return "", "", false
	}
	rest := text[1:]
	i := strings.IndexFunc(rest, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' })
	if i < 0 {
		name = rest
	} else {
		name, args = rest[:i], strings.TrimSpace(rest[i:])
	}
	if name == "" {
		return "", "", false
	}
	return name, args, true
}

// Submit applies the submit rules to in. The input is cleared only after the Core
// accepts; on failure the text, mentions and chips stay and Outcome.Err carries the
// Core's reason. known lists the command names the Core offers.
func Submit(ctx context.Context, in *Input, core Core, known []string) Outcome {
	chips := in.Chips()
	text := in.Expand()
	if strings.TrimSpace(text) == "" && len(chips) == 0 {
		return Outcome{}
	}
	for _, c := range chips {
		if c.Kind == ChipAttachment && c.Pending {
			return Outcome{Err: ErrPendingUpload} // nothing is sent before the upload
		}
	}
	raw := in.Buffer.Text()
	var out Outcome
	switch {
	case strings.HasPrefix(raw, "!"):
		cmd := strings.TrimSpace(strings.TrimPrefix(text, "!"))
		if cmd == "" {
			return Outcome{}
		}
		out = Outcome{Action: ActionShell, Err: core.Shell(ctx, cmd)}
	default:
		name, args, ok := ParseSlash(text)
		if ok && strings.HasPrefix(raw, "/") && contains(known, name) {
			out = Outcome{Action: ActionCommand, Err: core.Command(ctx, name, args)}
			break
		}
		req := PromptRequest{Text: text}
		for _, c := range chips {
			switch c.Kind {
			case ChipMention:
				req.Mentions = append(req.Mentions, Mention{Kind: c.TargetKind, Name: c.Label})
			case ChipAttachment:
				req.Attachments = append(req.Attachments, Attachment{Name: c.Label, Ref: c.Ref, Mime: c.Mime})
			}
		}
		out = Outcome{Action: ActionPrompt, Err: core.Prompt(ctx, req)}
	}
	if out.Err == nil {
		in.SetText("")
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Uploader uploads a pasted file or image through the Core.
type Uploader interface {
	Upload(ctx context.Context, name, mime string, data []byte) (Attachment, error)
}

// Attach uploads data and, only after the upload succeeds, inserts an attachment chip.
// On failure the input is untouched and the error carries the reason.
func Attach(ctx context.Context, in *Input, up Uploader, name, mime string, data []byte) error {
	att, err := up.Upload(ctx, name, mime, data)
	if err != nil {
		return err
	}
	label := att.Name
	if label == "" {
		label = name
	}
	return in.InsertChip(Chip{Kind: ChipAttachment, Label: label, Ref: att.Ref, Mime: att.Mime})
}
