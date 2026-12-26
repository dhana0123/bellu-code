package main

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// Feature: bellu-code-tui, Property 60: Short flags equal long flags
// **Validates: Requirements 20.48**
func TestPropSFShortFlagsEqualLong(t *testing.T) {
	dir := t.TempDir()
	termtest.Check(t, func(rt *rapid.T) {
		val := rapid.SampledFrom([]string{"", " ", "abc", "ses_1", "hello world", "x=y", "a/b"})
		type item struct {
			short, long string
			arg         string
			hasArg      bool
		}
		var items []item
		if rapid.Bool().Draw(rt, "c") {
			items = append(items, item{short: "-c", long: "--continue"})
		}
		if rapid.Bool().Draw(rt, "s") {
			items = append(items, item{short: "-s", long: "--session", arg: val.Draw(rt, "sv"), hasArg: true})
		}
		if rapid.Bool().Draw(rt, "p") {
			items = append(items, item{short: "-p", long: "--prompt", arg: val.Draw(rt, "pv"), hasArg: true})
		}
		if rapid.Bool().Draw(rt, "model") {
			items = append(items, item{short: "--model", long: "--model", arg: val.Draw(rt, "mv"), hasArg: true})
		}
		if rapid.Bool().Draw(rt, "logs") {
			items = append(items, item{short: "--print-logs", long: "--print-logs"})
		}
		order := rapid.Permutation(items).Draw(rt, "order")
		withDir := rapid.Bool().Draw(rt, "dir")
		dirAt := rapid.IntRange(0, len(order)).Draw(rt, "dirAt")

		build := func(long bool) []string {
			var args []string
			for i, it := range order {
				if withDir && i == dirAt {
					args = append(args, dir)
				}
				name := it.short
				if long {
					name = it.long
				}
				args = append(args, name)
				if it.hasArg {
					args = append(args, it.arg)
				}
			}
			if withDir && dirAt == len(order) {
				args = append(args, dir)
			}
			return args
		}

		sf, shelp, serr := parseTUIFlags(build(false))
		lf, lhelp, lerr := parseTUIFlags(build(true))
		if sf != lf || shelp != lhelp {
			rt.Fatalf("short %+v/%v differs from long %+v/%v", sf, shelp, lf, lhelp)
		}
		if (serr == nil) != (lerr == nil) || (serr != nil && serr.Error() != lerr.Error()) {
			rt.Fatalf("short error %v differs from long error %v", serr, lerr)
		}
	})
}
