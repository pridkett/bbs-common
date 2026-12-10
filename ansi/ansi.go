// Package ansi has helpers for classic BBS ANSI output: DOS color
// attributes as SGR sequences, and stripping control sequences for callers
// whose terminals lack color or ANSI support.
package ansi

import (
	"fmt"
	"strings"
	"unicode"
)

// Reset restores default attributes.
const Reset = "\x1b[0m"

// Clear erases the screen and homes the cursor.
const Clear = "\x1b[2J\x1b[H"

// Attribute renders a complete DOS attribute: foreground, background and blink.
// Attribute 142 is blinking yellow on black, not a bright background.
func Attribute(a byte) string {
	fg := [...]int{30, 34, 32, 36, 31, 35, 33, 37, 90, 94, 92, 96, 91, 95, 93, 97}
	bg := [...]int{40, 44, 42, 46, 41, 45, 43, 47}
	code := fmt.Sprintf("\x1b[0;%d;%d", fg[a&15], bg[(a>>4)&7])
	if a&128 != 0 {
		code += ";5"
	}
	return code + "m"
}

// Color maps DOS BGR color numbers to ANSI SGR. 16–23 select backgrounds.
func Color(n int) string {
	palette := [...]int{30, 34, 32, 36, 31, 35, 33, 37, 90, 94, 92, 96, 91, 95, 93, 97}
	if n >= 0 && n < 16 {
		return fmt.Sprintf("\x1b[%dm", palette[n])
	}
	if n >= 16 && n < 24 {
		return fmt.Sprintf("\x1b[%dm", palette[n-16]+10)
	}
	return ""
}

// StripColors removes ANSI SGR sequences while preserving cursor, clear,
// and other terminal control sequences used by the full-screen interface.
func StripColors(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); {
		if i+1 < len(s) && s[i] == '\x1b' && s[i+1] == '[' {
			end := i + 2
			for end < len(s) && (s[end] < 0x40 || s[end] > 0x7e) {
				end++
			}
			if end < len(s) {
				if s[end] != 'm' {
					out.WriteString(s[i : end+1])
				}
				i = end + 1
				continue
			}
		}
		out.WriteByte(s[i])
		i++
	}
	return out.String()
}

// StripSequences removes terminal control sequences for terminals without ANSI support.
func StripSequences(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '\x1b' {
			out.WriteByte(s[i])
			i++
			continue
		}
		i++
		if i >= len(s) {
			break
		}
		switch s[i] {
		case '[':
			i++
			for i < len(s) && (s[i] < 0x40 || s[i] > 0x7e) {
				i++
			}
			if i < len(s) {
				i++
			}
		case ']':
			i++
			for i < len(s) {
				if s[i] == '\a' {
					i++
					break
				}
				if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '\\' {
					i += 2
					break
				}
				i++
			}
		default:
			// Consume a single-character ESC control sequence.
			i++
		}
	}
	return out.String()
}

// Plain makes untrusted single-line text safe for terminal output. It intentionally
// does not evaluate caret, pipe, MCI, ANSI or OSC sequences.
func Plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}
