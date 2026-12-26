package term

import (
	"io"
	"strings"
)

// Bell writes BEL.
func Bell(w io.Writer) error {
	_, err := io.WriteString(w, "\a")
	return err
}

func cleanNotifyText(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == ';' {
			return ' '
		}
		return r
	}, s)
}

// NotifyOSC9 writes an OSC 9 desktop notification.
func NotifyOSC9(w io.Writer, message string) error {
	_, err := io.WriteString(w, "\x1b]9;"+cleanNotifyText(message)+"\a")
	return err
}

// NotifyOSC777 writes an OSC 777 notify sequence with title and body.
func NotifyOSC777(w io.Writer, title, body string) error {
	_, err := io.WriteString(w, "\x1b]777;notify;"+cleanNotifyText(title)+";"+cleanNotifyText(body)+"\a")
	return err
}

// Notify emits BEL plus one OSC notification. OSC 777 is used for terminals known to
// support it (env TERM_PROGRAM or VTE_VERSION), OSC 9 otherwise. Whether to notify at
// all (terminal unfocused) is decided by the store, not here.
func Notify(w io.Writer, env func(string) string, title, body string) error {
	if err := Bell(w); err != nil {
		return err
	}
	if env("VTE_VERSION") != "" || env("TERM_PROGRAM") == "WezTerm" || env("TERM_PROGRAM") == "foot" {
		return NotifyOSC777(w, title, body)
	}
	msg := title
	if body != "" {
		msg += ": " + body
	}
	return NotifyOSC9(w, msg)
}
