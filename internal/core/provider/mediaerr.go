package provider

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
)

// mediaLimitCodes are error codes some APIs send for media-count rejections.
var mediaLimitCodes = []string{"too_many_images", "too_many_videos", "too_many_pdfs", "too_many_audios"}

// mediaPattern is a media-limit phrase. notAfter, when set, rejects a match
// that is followed by a size unit (pixels, tokens, pages...), which is a
// different complaint.
type mediaPattern struct {
	re       *regexp.Regexp
	notAfter *regexp.Regexp
}

var afterUnit = regexp.MustCompile(`^\s*(?:pages?|tokens?|pixels?|px|bytes?)`)
var afterSizeUnit = regexp.MustCompile(`^\s*(?:pixels?|px|mb|mib|kb|kib|gb|gib|bytes?|pages?|tokens?)`)

// mediaLimitPatterns follow ai/src/provider-error.ts (mediaLimitPatterns);
// they run on the lower-cased text.
var mediaLimitPatterns = []mediaPattern{
	{regexp.MustCompile(`\btoo many (?:images?|pdfs?|videos?|audios?|media files?)\b`), afterUnit},
	{regexp.MustCompile(`\btoo much media\b`), nil},
	{regexp.MustCompile(`\b(?:image|pdf|video|audio) count exceeds (?:the )?(?:max(?:imum)?|limit)\b`), nil},
	{regexp.MustCompile(`\brequest contains \d+ (?:images?|pdfs?|videos?|audios?),?\s*exceeding (?:the )?(?:max(?:imum)?|limit)\b`), nil},
	{regexp.MustCompile(`\b(?:total )?number of (?:the )?(?:input )?(?:images?|pdfs?|videos?|audios?)\b.{0,20}\bexceeds?\b.{0,25}\b(?:max(?:imum)?|limit)\b`), nil},
	{regexp.MustCompile(`\bexceed(?:s|ed|ing) (?:the )?max(?:imum)? (?:allowed )?(?:number|count) of (?:images?|pdfs?|videos?|audios?)\b`), afterUnit},
	{regexp.MustCompile(`\bat most \d+ (?:new )?(?:image|pdf|video|audio)(?:s|\(s\))?\b`), afterUnit},
	{regexp.MustCompile(`\b(?:images?|pdfs?|videos?|audios?) exceed(?:s|ed)? the api limit\b`), nil},
	{regexp.MustCompile(`\ba request may include (?:one|\d+) (?:images?|pdfs?|videos?|audios?)\b`), nil},
}

func mediaLimitText(text string) bool {
	text = strings.ToLower(text)
	for _, c := range mediaLimitCodes {
		if strings.Contains(text, c) {
			return true
		}
	}
	for _, p := range mediaLimitPatterns {
		for _, loc := range p.re.FindAllStringIndex(text, -1) {
			if p.notAfter == nil || !p.notAfter.MatchString(text[loc[1]:]) {
				return true
			}
		}
	}
	return false
}

// IsMediaLimit reports whether err is a provider rejection that says the
// request has too many images or other media. Only client errors and
// failures without a status qualify; quota, rate-limit and auth failures
// never do.
func IsMediaLimit(err error) bool {
	var pe *Error
	if !errors.As(err, &pe) {
		return false
	}
	switch pe.Kind {
	case KindQuota, KindRateLimit, KindAuth:
		return false
	}
	switch pe.Status {
	case 0, http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
	default:
		return false
	}
	return mediaLimitText(pe.Message)
}
