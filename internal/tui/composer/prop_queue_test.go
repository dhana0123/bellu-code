package composer

import (
	"errors"
	"fmt"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 19: The prompt queue holds the first 20 in order
// **Validates: Requirements 5.14**
func TestQueueHoldsFirst20InOrder(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		var q Queue
		var model []string // expected queued texts, oldest first
		next := 0
		ops := rapid.IntRange(0, 80).Draw(rt, "ops")
		for i := 0; i < ops; i++ {
			if rapid.IntRange(0, 3).Draw(rt, "op") > 0 { // bias toward Add
				text := fmt.Sprintf("p%d", next)
				next++
				err := q.Add(PromptRequest{Text: text})
				if len(model) >= QueueLimit {
					if !errors.Is(err, ErrQueueFull) {
						rt.Fatalf("Add on full queue: err=%v, want ErrQueueFull", err)
					}
				} else {
					if err != nil {
						rt.Fatalf("Add: unexpected err %v", err)
					}
					model = append(model, text)
				}
			} else {
				got, ok := q.Pop()
				if ok != (len(model) > 0) {
					rt.Fatalf("Pop ok=%v with %d expected", ok, len(model))
				}
				if ok {
					if got.Text != model[0] {
						rt.Fatalf("Pop = %q, want %q", got.Text, model[0])
					}
					model = model[1:]
				}
			}
			items := q.Items()
			if len(items) > QueueLimit || len(items) != len(model) || q.Len() != len(model) {
				rt.Fatalf("len items=%d Len=%d model=%d", len(items), q.Len(), len(model))
			}
			for j, it := range items {
				if it.Text != model[j] {
					rt.Fatalf("item %d = %q, want %q", j, it.Text, model[j])
				}
			}
		}
	})
}
