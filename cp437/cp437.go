// Package cp437 converts between IBM code page 437, the character set of DOS
// ANSI art and door games, and UTF-8. Control bytes, including ESC, pass
// through unchanged, so ANSI sequences survive conversion.
package cp437

import (
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Rune returns the character for one CP437 byte.
func Rune(c byte) rune { return charmap.CodePage437.DecodeByte(c) }

// Byte returns the CP437 byte for r, if code page 437 has it.
func Byte(r rune) (byte, bool) { return charmap.CodePage437.EncodeRune(r) }

// Decode converts CP437 bytes to a UTF-8 string.
func Decode(data []byte) string {
	out := make([]byte, 0, len(data))
	return string(AppendUTF8(out, data))
}

// AppendUTF8 appends the UTF-8 form of CP437 src to dst.
func AppendUTF8(dst, src []byte) []byte {
	for _, c := range src {
		if c < 0x80 {
			dst = append(dst, c)
			continue
		}
		dst = utf8.AppendRune(dst, Rune(c))
	}
	return dst
}

// Encode converts UTF-8 text to CP437, replacing characters the code page
// lacks with '?'.
func Encode(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		if r < 0x80 {
			out = append(out, byte(r))
		} else if b, ok := Byte(r); ok {
			out = append(out, b)
		} else {
			out = append(out, '?')
		}
	}
	return out
}
