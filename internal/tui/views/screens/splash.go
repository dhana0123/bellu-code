package screens

import (
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// Splash timing (Requirements 21.108 and 21.109).
const (
	// SplashDelay is how long the first Core data may take before the splash
	// is drawn.
	SplashDelay = 500 * time.Millisecond
	// SplashMinShown is how long the splash stays once drawn.
	SplashMinShown = time.Second
)

// Texts under the wordmark.
const (
	TextConnecting = "Connecting to the Core…"
	TextLoading    = "Loading sessions…"
)

// Splash is the state of the Startup_Splash. It has no timers: the app root
// calls OnDelay 500 ms after start, OnData when the first Core data arrives
// and Expire when the hold time is over, passing the current time.
type Splash struct {
	shown     bool
	hidden    bool
	dataSeen  bool
	shownAt   time.Time
	connected bool
	err       string
}

// OnDelay is called SplashDelay after the start. It draws the splash unless
// data arrived or the splash was already decided.
func (s *Splash) OnDelay(now time.Time) {
	if s.dataSeen || s.hidden || s.shown {
		return
	}
	s.shown, s.shownAt = true, now
}

// OnData is called when the first Core data arrives. It returns how long the
// splash must stay (zero when it is hidden or was never drawn).
func (s *Splash) OnData(now time.Time) time.Duration {
	s.dataSeen = true
	if d := s.Remaining(now); d > 0 {
		return d
	}
	s.hidden = true
	return 0
}

// Remaining is the time the splash still has to stay after data arrived.
func (s *Splash) Remaining(now time.Time) time.Duration {
	if !s.shown || s.hidden {
		return 0
	}
	if left := s.shownAt.Add(SplashMinShown).Sub(now); left > 0 {
		return left
	}
	return 0
}

// Expire hides the splash when data arrived and the hold time is over.
func (s *Splash) Expire(now time.Time) {
	if s.dataSeen && s.shown && s.Remaining(now) == 0 {
		s.hidden = true
	}
}

// Visible reports whether the splash is drawn now.
func (s *Splash) Visible() bool { return s.shown && !s.hidden }

// Done reports whether the splash is over (hidden, or never drawn because the
// data came in time).
func (s *Splash) Done() bool { return s.hidden }

// DataSeen reports whether the first data arrived.
func (s *Splash) DataSeen() bool { return s.dataSeen }

// SetConnected switches the text from "Connecting to the Core…" to "Loading
// sessions…".
func (s *Splash) SetConnected() { s.connected = true }

// SetError shows the error with the Retry and Quit actions (Requirement
// 21.110). An empty text clears it.
func (s *Splash) SetError(text string) { s.err = text }

// Error returns the error shown.
func (s *Splash) Error() string { return s.err }

// Text is the line under the wordmark.
func (s *Splash) Text() string {
	if s.connected {
		return TextLoading
	}
	return TextConnecting
}

// SplashLines draws the splash in w x h cells: the wordmark in the `primary`
// token, then the spinner and the text in `text-weak`, or the error with the
// actions. spinner is one glyph (a static one when animations are off).
func SplashLines(w, h int, p Painter, s *Splash, spinner string) []string {
	return SplashLinesAt(w, h, p, s, spinner, 0, false)
}

// Shimmer draws s in `text-weak` with a bright band that crosses it from left
// to right every render.ShimmerPeriod, blended toward `text-strong`
// (Requirement 22.42). Without animate, with animations off or without color it
// is plain `text-weak` at once (Requirement 22.45).
func (p Painter) Shimmer(s string, elapsed time.Duration, animate bool) string {
	if !animate || !render.Animations() || p.NoColor || s == "" {
		return p.Paint("text-weak", s)
	}
	t := theme.Or(p.Colors)
	if t == nil {
		return s
	}
	from, err1 := t.Color(p.Mode, "text-weak")
	to, err2 := t.Color(p.Mode, "text-strong")
	if err1 != nil || err2 != nil {
		return s
	}
	return render.ShimmerText(s, elapsed, from, to)
}

// SplashLinesAt is SplashLines with the shimmer on the loading line: elapsed is
// the time since the splash started and animate is `tui.animations`.
func SplashLinesAt(w, h int, p Painter, s *Splash, spinner string, elapsed time.Duration, animate bool) []string {
	var body []string
	for _, r := range WordmarkRows {
		body = append(body, p.Paint("primary", center(r, w)))
	}
	body = append(body, "", p.Paint("primary", center(Name, w)), "")
	if s.err != "" {
		for _, l := range render.Wrap(s.err, max(w-4, 10)) {
			body = append(body, p.Paint("error", center(l, w)))
		}
		body = append(body, "", center("r Retry    q Quit", w))
	} else {
		text := spinner + " " + s.Text()
		pad := center(text, w)
		lead := pad[:len(pad)-len(text)]
		if !animate || !render.Animations() || p.NoColor {
			body = append(body, p.Paint("text-weak", pad))
		} else {
			body = append(body, lead+p.Shimmer(text, elapsed, animate))
		}
	}
	rows := make([]string, h)
	top := max((h-len(body))/2, 0)
	for i := range rows {
		line := ""
		if i >= top && i-top < len(body) {
			line = body[i-top]
		}
		rows[i] = fit(line, w)
		if render.Width(line) > w {
			rows[i] = render.Truncate(line, w)
		}
	}
	return rows
}

// SpinnerGlyph returns the spinner frame for an elapsed time, or the first
// frame when animations are off.
func SpinnerGlyph(elapsed time.Duration, animate bool) string {
	if !animate {
		return render.SpinnerFrames[0]
	}
	return render.SpinnerFrame(elapsed)
}
