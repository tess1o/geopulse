package note

import (
	"regexp"
	"strings"
	"unicode/utf16"
)

const (
	maxTitle   = 255
	maxSnippet = 500
)

var (
	codeBlocks = regexp.MustCompile("(?s)```.*?```")
	markdown   = regexp.MustCompile("[#*_`>\\[\\]()]")
	spaces     = regexp.MustCompile(`[\s\v]+`)
)

func trim(text string) string { return strings.TrimSpace(text) }

func title(text string) *string {
	if text = trim(text); text == "" {
		return nil
	}
	return &text
}

// snippet is the beginning of a note without its formatting.
func snippet(content string) string {
	content = markdown.ReplaceAllString(codeBlocks.ReplaceAllString(content, " "), " ")
	return shorten(trim(spaces.ReplaceAllString(content, " ")), maxSnippet)
}

// shorten counts characters like Java and JavaScript do: an emoji is two. It does not cut one in half.
func shorten(text string, most int) string {
	if len(text) <= most {
		return text
	}
	units := utf16.Encode([]rune(text))
	if len(units) <= most {
		return text
	}
	units = units[:max(most-1, 0)]
	if n := len(units); n > 0 && utf16.IsSurrogate(rune(units[n-1])) && units[n-1] < 0xDC00 {
		units = units[:n-1]
	}
	return trim(string(utf16.Decode(units))) + "…"
}
