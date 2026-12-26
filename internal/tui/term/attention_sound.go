package term

import (
	"context"
	"embed"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Attention events that play a sound (Requirement 21.154).
const (
	SoundDone         = "done"
	SoundQuestion     = "question"
	SoundPermission   = "permission"
	SoundError        = "error"
	SoundSubagentDone = "subagent_done"
)

// SoundEvents lists the events that have a sound.
func SoundEvents() []string {
	return []string{SoundDone, SoundQuestion, SoundPermission, SoundError, SoundSubagentDone}
}

// The sounds are original tones written by sounds/gen.go.
//
//go:generate sh -c "cd sounds && go run gen.go"
//go:embed sounds/*.wav
var soundFS embed.FS

// SoundData returns the embedded WAV file of an event.
func SoundData(event string) ([]byte, error) {
	b, err := soundFS.ReadFile("sounds/" + event + ".wav")
	if err != nil {
		return nil, errors.New("no sound for event " + event)
	}
	return b, nil
}

// ScaleVolume returns a copy of a 16 bit PCM WAV file with every sample
// multiplied by volume, which is clamped to 0..1. A file in another format is
// returned unchanged, so a player never gets a broken file.
func ScaleVolume(wav []byte, volume float64) []byte {
	const header = 44
	if len(wav) <= header || string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" ||
		binary.LittleEndian.Uint16(wav[20:]) != 1 || binary.LittleEndian.Uint16(wav[34:]) != 16 {
		return wav
	}
	if math.IsNaN(volume) {
		volume = 0
	}
	volume = math.Max(0, math.Min(1, volume))
	out := append([]byte(nil), wav...)
	for i := header; i+1 < len(out); i += 2 {
		s := int16(binary.LittleEndian.Uint16(out[i:]))
		binary.LittleEndian.PutUint16(out[i:], uint16(int16(math.Round(float64(s)*volume))))
	}
	return out
}

// SoundPlayer plays the attention sounds with the platform player. Every field
// is optional; the zero value uses the running system.
type SoundPlayer struct {
	// GOOS names the platform; empty uses runtime.GOOS.
	GOOS string
	// LookPath finds a player; nil uses exec.LookPath.
	LookPath func(name string) (string, error)
	// Run starts the player and waits for it; nil uses os/exec.
	Run func(ctx context.Context, path string, args ...string) error
	// TempDir holds the temporary sound file; empty uses os.TempDir.
	TempDir string
	// Bell receives the terminal bell when no player works; nil sends nothing.
	Bell io.Writer
	// Timeout bounds one playback; zero is 5 seconds.
	Timeout time.Duration
}

// playerCandidate is one way to play a file.
type playerCandidate struct {
	name string
	args func(file string) []string
}

func (p SoundPlayer) candidates() []playerCandidate {
	goos := p.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	afplay := playerCandidate{"afplay", func(f string) []string { return []string{f} }}
	paplay := playerCandidate{"paplay", func(f string) []string { return []string{f} }}
	aplay := playerCandidate{"aplay", func(f string) []string { return []string{"-q", f} }}
	ps := func(name string) playerCandidate {
		return playerCandidate{name, func(f string) []string {
			// The path goes in a single-quoted PowerShell string.
			q := "'" + strings.ReplaceAll(f, "'", "''") + "'"
			return []string{"-NoProfile", "-NonInteractive", "-Command", "(New-Object Media.SoundPlayer " + q + ").PlaySync()"}
		}}
	}
	switch goos {
	case "darwin":
		return []playerCandidate{afplay}
	case "windows":
		return []playerCandidate{ps("powershell"), ps("pwsh")}
	case "linux", "freebsd", "openbsd", "netbsd":
		return []playerCandidate{paplay, aplay}
	}
	return []playerCandidate{afplay, paplay, aplay, ps("powershell")}
}

// Play plays the sound of event at volume (0 to 1) and reports whether a player
// played it. When no player is available, the player fails or the event is
// unknown, Play writes the terminal bell to Bell and reports false; it never
// returns an error and shows nothing to the user (Requirement 21.157).
func (p SoundPlayer) Play(event string, volume float64) bool {
	if volume <= 0 { // a muted sound plays nothing and does not ring the bell
		return true
	}
	if p.play(event, volume) {
		return true
	}
	if p.Bell != nil {
		_ = Bell(p.Bell)
	}
	return false
}

func (p SoundPlayer) play(event string, volume float64) bool {
	data, err := SoundData(event)
	if err != nil {
		return false
	}
	look := p.LookPath
	if look == nil {
		look = exec.LookPath
	}
	run := p.Run
	if run == nil {
		run = func(ctx context.Context, path string, args ...string) error {
			return exec.CommandContext(ctx, path, args...).Run()
		}
	}
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	var file string
	for _, c := range p.candidates() {
		path, err := look(c.name)
		if err != nil || path == "" {
			continue
		}
		if file == "" { // write the scaled file once, for the first player found
			f, err := os.CreateTemp(p.TempDir, "bellu-sound-*.wav")
			if err != nil {
				return false
			}
			file = f.Name()
			defer os.Remove(file)
			_, werr := f.Write(ScaleVolume(data, volume))
			if cerr := f.Close(); werr != nil || cerr != nil {
				return false
			}
			file = filepath.Clean(file)
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		err = run(ctx, path, c.args(file)...)
		cancel()
		if err == nil {
			return true
		}
	}
	return false
}
