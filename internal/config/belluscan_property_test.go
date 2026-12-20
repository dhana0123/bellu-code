package config

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func belluScanGen() *rapid.Generator[BelluScan] {
	return rapid.Custom(func(t *rapid.T) BelluScan {
		c := BelluScan{On: map[string]bool{}}
		for _, k := range BelluScanKinds {
			switch rapid.IntRange(0, 2).Draw(t, k) {
			case 1:
				c.On[k] = true
			case 2:
				c.On[k] = false
			}
		}
		return c
	})
}

// Property 1: Default kinds with a binary.
// **Validates: Requirements 2.1, 2.2**
func TestPropertyKindsWithBinary(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c := belluScanGen().Draw(t, "cfg")
		var want []string
		for _, k := range BelluScanKinds {
			if v, set := c.On[k]; !set || v {
				want = append(want, k)
			}
		}
		if got := c.Kinds(true); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v want %v", got, want)
		}
	})
}

// Property 2: No kinds without a binary.
// **Validates: Requirements 2.3, 3.1**
func TestPropertyNoKindsWithoutBinary(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c := belluScanGen().Draw(t, "cfg")
		if got := c.Kinds(false); len(got) != 0 {
			t.Fatalf("got %v", got)
		}
	})
}

// Property 3: Invalid boolean rejected.
// **Validates: Requirements 2.5**
func TestPropertyInvalidBoolRejected(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		kind := rapid.SampledFrom(BelluScanKinds).Draw(t, "kind")
		val := rapid.StringMatching(`[A-Za-z0-9_.-]{1,12}`).
			Filter(func(s string) bool { _, err := strconv.ParseBool(s); return err != nil }).Draw(t, "val")
		key := "scanners.belluscan." + kind
		env := func(k string) (string, bool) {
			if k == envName(key) {
				return val, true
			}
			return "", false
		}
		_, err := LoadBelluScan(env)
		if err == nil {
			t.Fatalf("%q accepted", val)
		}
		if !strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), val) {
			t.Fatalf("error %q lacks key or value", err)
		}
	})
}
