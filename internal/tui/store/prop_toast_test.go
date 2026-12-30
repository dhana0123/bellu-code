package store

import (
	"reflect"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// tsModelAdd is the reference for AddToast: append, then while over the cap
// drop the oldest non-error toast (or the oldest toast when all are errors).
func tsModelAdd(list []Toast, t Toast) []Toast {
	out := append(append([]Toast(nil), list...), t)
	for len(out) > MaxToasts {
		drop := 0
		for i, x := range out {
			if x.Level != ToastError {
				drop = i
				break
			}
		}
		out = append(out[:drop:drop], out[drop+1:]...)
	}
	return out
}

// Feature: bellu-code-tui, Property 42: Toasts are bounded and error toasts survive
// **Validates: Requirements 13.7, 13.8**
func TestPropToasts(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		var list []Toast
		var now int64 = 1000
		nextID := 0
		steps := rapid.IntRange(1, 60).Draw(rt, "steps")
		for n := 0; n < steps; n++ {
			switch rapid.IntRange(0, 3).Draw(rt, "op") {
			case 0, 1: // push
				level := rapid.SampledFrom([]ToastLevel{ToastInfo, ToastSuccess, ToastWarning, ToastError}).Draw(rt, "level")
				nextID++
				tt := Toast{ID: nextID, Level: level, Text: "x"}
				if level != ToastError {
					tt.ExpiresAt = now + ToastTTLMS
				}
				before := list
				list = AddToast(list, tt)
				if want := tsModelAdd(before, tt); !reflect.DeepEqual(list, want) {
					rt.Fatalf("AddToast = %v, want %v", list, want)
				}
				hadNonError := false
				for _, x := range before {
					if x.Level != ToastError {
						hadNonError = true
					}
				}
				if level == ToastError && len(before) >= MaxToasts && !hadNonError {
					continue // all-error overflow may drop an old error
				}
				if level == ToastError {
					found := false
					for _, x := range list {
						if x.ID == tt.ID {
							found = true
						}
					}
					if !found {
						rt.Fatalf("new error toast dropped: %v", list)
					}
				}
			case 2: // advance clock and expire
				now += int64(rapid.IntRange(0, 7000).Draw(rt, "dt"))
				before := list
				list = ExpireToasts(list, now)
				var want []Toast
				for _, x := range before {
					if x.Level == ToastError || x.ExpiresAt > now {
						want = append(want, x)
					}
				}
				if len(list) != len(want) || (len(want) > 0 && !reflect.DeepEqual(list, want)) {
					rt.Fatalf("ExpireToasts(now=%d) = %v, want %v", now, list, want)
				}
			case 3: // dismiss
				if len(list) == 0 {
					continue
				}
				i := rapid.IntRange(0, len(list)-1).Draw(rt, "dismiss")
				list = append(append([]Toast(nil), list[:i]...), list[i+1:]...)
			}
			if len(list) > MaxToasts {
				rt.Fatalf("%d toasts visible, max %d", len(list), MaxToasts)
			}
		}
		// Error toasts never expire however far the clock advances.
		errs := 0
		for _, x := range list {
			if x.Level == ToastError {
				errs++
			}
		}
		far := ExpireToasts(list, now+1_000_000_000)
		if len(far) != errs {
			rt.Fatalf("after far expiry %d toasts remain, want %d errors only", len(far), errs)
		}
	})
}

// Feature: bellu-code-tui, Property 42: Toasts are bounded and error toasts survive
// **Validates: Requirements 13.7, 13.8**
func TestPropErrorToastText(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		text := rapid.String().Draw(rt, "text")
		got := ErrorToastText(text)
		if utf8.RuneCountInString(got) > MaxErrorToastLen {
			rt.Fatalf("toast text has %d runes, max %d", utf8.RuneCountInString(got), MaxErrorToastLen)
		}
		if utf8.RuneCountInString(text) <= MaxErrorToastLen && got != text {
			rt.Fatalf("short text altered: %q -> %q", text, got)
		}
	})
}
