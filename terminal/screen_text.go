package terminal

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// ValidScreenText permits printable Unicode and bounded ANSI screen drawing.
// Device queries, OSC/DCS, terminal mode changes and arbitrary control strings
// are not artwork. Form feed is an explicit page separator, not a raw command.
func ValidScreenText(text string, ansi bool) bool {
	if !utf8.ValidString(text) {
		return false
	}
	visible := false
	for i := 0; i < len(text); {
		if text[i] == 0x1b {
			if !ansi || i+1 >= len(text) {
				return false
			}
			if text[i+1] == '7' || text[i+1] == '8' {
				i += 2
				continue
			}
			if text[i+1] != '[' {
				return false
			}
			start := i + 2
			end := start
			for end < len(text) && (text[end] >= '0' && text[end] <= '9' || text[end] == ';' || text[end] == '?') {
				end++
				if end-start > 64 {
					return false
				}
			}
			if end >= len(text) {
				return false
			}
			params, final := text[start:end], text[end]
			if strings.Contains(params, "?") {
				if params != "?25" || final != 'h' && final != 'l' {
					return false
				}
			} else {
				if !strings.ContainsRune("ABCDEFGHJKLMPSTX@`adefmsu", rune(final)) {
					return false
				}
				parts := strings.Split(params, ";")
				if len(parts) > 16 {
					return false
				}
				for _, p := range parts {
					if len(p) > 4 {
						return false
					}
				}
			}
			i = end + 1
			continue
		}
		r, n := utf8.DecodeRuneInString(text[i:])
		i += n
		if r == '\n' || r == '\r' || r == '\t' || r == '\f' {
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return false
		}
		if !unicode.IsSpace(r) {
			visible = true
		}
	}
	return visible
}
