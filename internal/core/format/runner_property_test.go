//go:build unix

package format

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

// Feature: bellu-agent-parity, Property 32: Formatter selection
//
// **Validates: Requirements 20.1, 20.2, 20.3, 20.5**
func TestParityProperty32FormatterSelection(t *testing.T) {
	exts := []string{".go", ".ts", ".md"}
	rapid.Check(t, func(rt *rapid.T) {
		fx := newFixture(t)
		n := rapid.IntRange(0, 5).Draw(rt, "formatters")
		var list []Formatter
		type spec struct {
			name string
			ext  string
			code int // 0 ok, 1 fail, 2 hang past the timeout
		}
		var specs []spec
		for i := 0; i < n; i++ {
			s := spec{name: fmt.Sprintf("f%d", i), ext: rapid.SampledFrom(exts).Draw(rt, "ext"), code: rapid.IntRange(0, 2).Draw(rt, "code")}
			body := "echo " + s.name + " >> " + fx.log + "\n"
			switch s.code {
			case 1:
				body += "exit 1\n"
			case 2:
				body += "sleep 5\n"
			}
			exe := script(t, fx.bin, s.name, body)
			specs = append(specs, s)
			list = append(list, Formatter{Name: s.name, Command: []string{exe, FileToken}, Extensions: []string{s.ext}})
		}
		file := "x" + rapid.SampledFrom(exts).Draw(rt, "file")
		setting := rapid.SampledFrom([]string{"unset", "false", "true"}).Draw(rt, "setting")
		var fs *config.Formatters
		switch setting {
		case "false":
			fs = &config.Formatters{}
		case "true":
			fs = &config.Formatters{Enabled: true}
		}
		r := fx.runner()
		r.Timeout = 150 * time.Millisecond
		r.List = func() []Formatter { return Resolve(fs, list) }
		start := time.Now()
		ok := r.Format(context.Background(), file)
		took := time.Since(start)
		var want []string
		wantOK := false
		if setting == "true" {
			for _, s := range specs {
				if !strings.HasSuffix(file, s.ext) {
					continue
				}
				want = append(want, s.name)
				if s.code == 0 {
					wantOK = true
					break
				}
			}
		}
		got := strings.Fields(readLog(t, fx.log))
		if strings.Join(got, ",") != strings.Join(want, ",") || ok != wantOK {
			rt.Fatalf("setting %s file %s: ran %v ok %v, want %v ok %v", setting, file, got, ok, want, wantOK)
		}
		if limit := time.Duration(len(want))*(r.Timeout+1200*time.Millisecond) + time.Second; took > limit {
			rt.Fatalf("took %v for %d runs", took, len(want))
		}
	})
}
