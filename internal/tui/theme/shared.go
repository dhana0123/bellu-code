package theme

import "sync"

var (
	sharedOnce  sync.Once
	sharedBellu *Theme
)

// Shared returns the Bellu theme, resolved once for the process. Views that
// paint without a Profile use it when the state holds no other theme. It is nil
// only if the embedded theme is broken.
func Shared() *Theme {
	sharedOnce.Do(func() { sharedBellu, _ = Bellu() })
	return sharedBellu
}

// Or returns t, or the shared Bellu theme when t is nil.
func Or(t *Theme) *Theme {
	if t != nil {
		return t
	}
	return Shared()
}
