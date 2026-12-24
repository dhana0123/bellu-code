package openaicompat

import (
	"strconv"
	"strings"
	"unicode/utf16"
)

// idFamily selects the tool call id pattern a model family accepts.
type idFamily int

const (
	idFamilyNone    idFamily = iota
	idFamilyMistral          // ^[A-Za-z0-9]{9}$
	idFamilyClaude           // [A-Za-z0-9_-] only
	idFamilyOpenAI           // at most 40 characters
)

const openAIIDMax = 40

var mistralFamilies = []string{"mistral", "codestral", "devstral", "magistral", "ministral", "pixtral"}

// familyOf picks the id family from the provider id, the model id and the
// explicit Mistral flag (Config.Mistral).
func familyOf(providerID, modelID string, mistral bool) idFamily {
	p, m := strings.ToLower(providerID), strings.ToLower(modelID)
	if mistral {
		return idFamilyMistral
	}
	for _, f := range mistralFamilies {
		if strings.Contains(m, f) || strings.Contains(p, f) {
			return idFamilyMistral
		}
	}
	if strings.Contains(m, "claude") {
		return idFamilyClaude
	}
	if p == "openai" || p == "azure" || strings.HasPrefix(m, "openai/") {
		return idFamilyOpenAI
	}
	return idFamilyNone
}

func isAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func validMistralID(id string) bool {
	if len(id) != 9 {
		return false
	}
	for i := 0; i < 9; i++ {
		if !isAlnum(id[i]) {
			return false
		}
	}
	return true
}

func validClaudeID(id string) bool {
	if id == "" {
		return false
	}
	for i := 0; i < len(id); i++ {
		if c := id[i]; !isAlnum(c) && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func validIDFor(f idFamily, id string) bool {
	switch f {
	case idFamilyMistral:
		return validMistralID(id)
	case idFamilyClaude:
		return validClaudeID(id)
	case idFamilyOpenAI:
		return len(id) <= openAIIDMax
	}
	return true
}

// mistralHash is the two-seed FNV-style hash of OpenCode's mistral-tool-id.ts,
// producing 9 base-36 characters.
func mistralHash(value string) string {
	units := utf16.Encode([]rune(value))
	one := func(seed uint32) string {
		r := seed
		for _, u := range units {
			r = (r ^ uint32(u)) * 16777619
		}
		s := strconv.FormatUint(uint64(r), 36)
		for len(s) < 7 {
			s = "0" + s
		}
		return s
	}
	s := one(2166136261) + one(2246822519)
	return s[len(s)-9:]
}

// candidate builds the attempt-th rewrite of id for the family. Attempt 0 is
// the plain rewrite; later attempts add a deterministic suffix.
func candidate(f idFamily, id string, attempt int) string {
	switch f {
	case idFamilyMistral:
		if attempt == 0 {
			return mistralHash(id)
		}
		return mistralHash(id + ":" + strconv.Itoa(attempt))
	case idFamilyClaude:
		b := []byte(id)
		for i, c := range b {
			if !isAlnum(c) && c != '_' && c != '-' {
				b[i] = '_'
			}
		}
		s := string(b)
		if s == "" {
			s = "_"
		}
		if attempt > 0 {
			s += "_" + strconv.Itoa(attempt)
		}
		return s
	case idFamilyOpenAI:
		if attempt == 0 {
			return cutBytes(id, openAIIDMax)
		}
		suffix := "_" + strconv.Itoa(attempt)
		return cutBytes(id, openAIIDMax-len(suffix)) + suffix
	}
	return id
}

// cutBytes truncates s to at most n bytes without splitting a UTF-8 rune.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

// idNormalizer returns a request-scoped, consistent and injective rewrite of
// tool call ids for the family. Ids that already match the family pattern pass
// through unchanged and are reserved first, so a rewritten id never collides
// with one of them. ids lists every tool call id of the request.
func idNormalizer(family idFamily, ids []string) func(string) string {
	if family == idFamilyNone {
		return func(id string) string { return id }
	}
	used := map[string]bool{}
	for _, id := range ids {
		if validIDFor(family, id) {
			used[id] = true
		}
	}
	memo := map[string]string{}
	return func(id string) string {
		if validIDFor(family, id) {
			return id
		}
		if v, ok := memo[id]; ok {
			return v
		}
		attempt := 0
		c := candidate(family, id, attempt)
		for used[c] {
			attempt++
			c = candidate(family, id, attempt)
		}
		used[c] = true
		memo[id] = c
		return c
	}
}
