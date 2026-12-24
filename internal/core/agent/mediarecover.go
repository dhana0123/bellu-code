package agent

import (
	"fmt"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// MaxMediaRecoveries is the number of media recoveries one turn may use
// (OpenCode runner/llm.ts MAX_MEDIA_RECOVERIES).
const MaxMediaRecoveries = 4

// CountMedia returns the number of images in msgs: user images and tool
// result images.
func CountMedia(msgs []provider.Message) int {
	n := 0
	for _, m := range msgs {
		n += len(m.Images) + len(m.ToolImages)
	}
	return n
}

// mediaKeep is the number of newest images kept by recovery number step
// (0-based) when the request holds n: each recovery drops the older half;
// from the fourth on, none stay.
func mediaKeep(n, step int) int {
	if step >= MaxMediaRecoveries-1 {
		return 0
	}
	return n / 2
}

// ShrinkMedia returns a copy of msgs with the oldest images replaced by a
// text note, for recovery number step (0-based). It reports false when the
// request holds no image. msgs is not modified.
func ShrinkMedia(msgs []provider.Message, step int) ([]provider.Message, bool) {
	n := CountMedia(msgs)
	if n == 0 {
		return msgs, false
	}
	return LimitMedia(msgs, mediaKeep(n, step)), true
}

// LimitMedia returns a copy of msgs that keeps only the newest keep images.
// Each removed image becomes a text note, appended to its message, that
// names it by its position in the request. msgs is not modified.
func LimitMedia(msgs []provider.Message, keep int) []provider.Message {
	n := CountMedia(msgs)
	if n <= keep {
		return msgs
	}
	cut := n - keep // the oldest cut images go
	out := make([]provider.Message, len(msgs))
	pos := 0
	trim := func(imgs []provider.Image, text *string) []provider.Image {
		if len(imgs) == 0 {
			return imgs
		}
		var kept []provider.Image
		for _, im := range imgs {
			pos++
			if pos <= cut {
				note := fmt.Sprintf("[Image %d of %d (%s) was removed to reduce the request size and is no longer visible. "+
					"Do not make claims about its contents from memory. If needed, retrieve it again with an available tool or ask the user to attach it again.]",
					pos, n, im.MediaType)
				if *text != "" {
					*text += "\n"
				}
				*text += note
				continue
			}
			kept = append(kept, im)
		}
		return kept
	}
	for i, m := range msgs {
		m.Images = trim(m.Images, &m.Text)
		m.ToolImages = trim(m.ToolImages, &m.Text)
		out[i] = m
	}
	return out
}
