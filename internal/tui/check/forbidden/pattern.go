package forbidden

import (
	"regexp"
	"strconv"
	"sync"
)

// The two words of the forbidden term are held as rune code point slices so
// that neither this source nor its tests spell the term literally.
var (
	wordOne = []rune{0x6f, 0x70, 0x65, 0x6e}
	wordTwo = []rune{0x63, 0x6f, 0x64, 0x65}
)

// maxGap bounds the run of separator characters between the two words that
// the scanner recognises. It keeps the overlap between chunks finite.
const maxGap = 1000

// window is the longest byte span a match can occupy and is the overlap kept
// between consecutive chunks.
var window = len(string(wordOne)) + len(string(wordTwo)) + maxGap

const sepClass = `[\s_-]`

// Variant joins the two words with sep. Tests and callers use it to build
// inputs without spelling the term.
func Variant(sep string) string { return string(wordOne) + sep + string(wordTwo) }

// Words returns copies of the two fragments as strings.
func Words() (string, string) { return string(wordOne), string(wordTwo) }

// Pattern returns the case-insensitive pattern word1 [\s_-]* word2.
func Pattern() *regexp.Regexp { return buildPattern(`*`) }

var (
	scanOnce sync.Once
	scanRe   *regexp.Regexp
)

// scanPattern is Pattern with the separator run bounded by maxGap.
func scanPattern() *regexp.Regexp {
	scanOnce.Do(func() { scanRe = buildPattern(`{0,` + strconv.Itoa(maxGap) + `}`) })
	return scanRe
}

func buildPattern(quant string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)` + regexp.QuoteMeta(string(wordOne)) + sepClass + quant + regexp.QuoteMeta(string(wordTwo)))
}
