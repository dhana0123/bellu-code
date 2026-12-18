package provider

import (
	"net/http"
	"regexp"
	"strings"
)

// tooLongText matches the wording providers use when a request's input does
// not fit the model's context window. Each entry is checked against the
// lower-cased error text.
var tooLongText = []*regexp.Regexp{
	// Error codes some APIs put in the body or message.
	regexp.MustCompile(`context_length_exceeded`),
	regexp.MustCompile(`model_context_window_exceeded`),
	regexp.MustCompile(`request_too_large`),
	// Anthropic, Bedrock and similar.
	regexp.MustCompile(`prompt is too long`),
	regexp.MustCompile(`prompt too long`),
	regexp.MustCompile(`input is too long`),
	regexp.MustCompile(`number of input tokens exceeds`),
	regexp.MustCompile(`(?:input|prompt) token count.*exceeds`),
	regexp.MustCompile(`tokens?.*exceeds the limit of \d+`),
	regexp.MustCompile(`too many input tokens`),
	regexp.MustCompile(`too many tokens`),
	regexp.MustCompile(`token limit exceeded`),
	// OpenAI, chat-completions servers, Gemini and local runtimes.
	regexp.MustCompile(`maximum context length`),
	regexp.MustCompile(`context (?:length|window|size)[^.]{0,40}(?:exceed|only|limit|is \d)`),
	regexp.MustCompile(`exceeds? (?:the )?(?:available |model'?s )?(?:context|maximum (?:input|prompt|context))`),
	regexp.MustCompile(`(?:longer|greater|larger) than the (?:model'?s )?(?:context|maximum)`),
	regexp.MustCompile(`maximum (?:prompt|input) length`),
	regexp.MustCompile(`reduce the length of the (?:messages|prompt|input)`),
	regexp.MustCompile(`input length.*exceeds`),
	regexp.MustCompile(`tokens.*must be <= \d+`),
}

// notTooLong marks texts that look like the patterns above but are
// throttling or output-size complaints, which compaction cannot fix.
var notTooLong = []*regexp.Regexp{
	regexp.MustCompile(`rate.?limit`),
	regexp.MustCompile(`too many requests`),
	regexp.MustCompile(`please (?:wait|try again later)`),
	regexp.MustCompile(`per (?:minute|day|hour)`),
	regexp.MustCompile(`max_tokens (?:must|should) be`),
	regexp.MustCompile(`max_output_tokens`),
}

// TooLong reports whether a rejection with this status and text says the
// request input is longer than the model accepts. Only client errors and
// failures without a status qualify; a 429 is always a throttle.
func TooLong(status int, msg string) bool {
	if status == http.StatusTooManyRequests || (status != 0 && (status < 400 || status > 499)) {
		return false
	}
	text := strings.ToLower(msg)
	if text == "" {
		return false
	}
	for _, re := range notTooLong {
		if re.MatchString(text) {
			return false
		}
	}
	for _, re := range tooLongText {
		if re.MatchString(text) {
			return true
		}
	}
	return false
}
