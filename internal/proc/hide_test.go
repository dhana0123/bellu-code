package proc

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"testing"

	"pgregory.net/rapid"
)

// Validates: Requirements 2.4, 3.6
func TestPropHideStreamRule(t *testing.T) {
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	defer pw.Close()

	rapid.Check(t, func(t *rapid.T) {
		buf := &bytes.Buffer{}
		readers := []io.Reader{nil, os.Stdin, pr, buf}
		writers := []io.Writer{nil, os.Stdout, os.Stderr, pw, buf}
		cmd := exec.Command("x")
		cmd.Stdin = readers[rapid.IntRange(0, len(readers)-1).Draw(t, "in")]
		cmd.Stdout = writers[rapid.IntRange(0, len(writers)-1).Draw(t, "out")]
		cmd.Stderr = writers[rapid.IntRange(0, len(writers)-1).Draw(t, "err")]
		in, out, errw := cmd.Stdin, cmd.Stdout, cmd.Stderr

		Hide(cmd)

		wantIn := in
		if in == io.Reader(os.Stdin) {
			wantIn = nil
		}
		wantW := func(w io.Writer) io.Writer {
			if w == io.Writer(os.Stdout) || w == io.Writer(os.Stderr) {
				return nil
			}
			return w
		}
		if cmd.Stdin != wantIn {
			t.Fatalf("stdin: got %v want %v", cmd.Stdin, wantIn)
		}
		if cmd.Stdout != wantW(out) {
			t.Fatalf("stdout: got %v want %v", cmd.Stdout, wantW(out))
		}
		if cmd.Stderr != wantW(errw) {
			t.Fatalf("stderr: got %v want %v", cmd.Stderr, wantW(errw))
		}
	})
}
