// Package cells measures and fits UTF-8 text by terminal display width, the
// way a Western terminal draws it: box drawing, blocks and other East Asian
// ambiguous characters take one cell, wide characters two, combining marks
// none. ANSI escape sequences take no room and are kept intact.
//
// Use it wherever a column count matters (padding, clipping, centring)
// instead of len, which counts bytes.
package cells

import (
	"strings"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

var condition = func() *runewidth.Condition {
	c := runewidth.NewCondition()
	c.EastAsianWidth = false
	return c
}()

// RuneWidth is the number of cells r takes: 0, 1 or 2.
func RuneWidth(r rune) int { return condition.RuneWidth(r) }

// Width is the display width of s in cells, ignoring escape sequences.
func Width(s string) int {
	n := 0
	for i := 0; i < len(s); {
		if size := SequenceLength(s[i:]); size > 0 {
			i += size
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		n += RuneWidth(r)
		i += size
	}
	return n
}

// Truncate shortens s to at most width cells. When s does not fit, tail
// (such as "…" or "") takes the last cells. Escape sequences are kept, and
// a wide character that would straddle the edge is dropped.
func Truncate(s string, width int, tail string) string {
	if width <= 0 {
		return ""
	}
	if Width(s) <= width {
		return s
	}
	tw := Width(tail)
	if tw > width {
		tail, tw = "", 0
	}
	room := width - tw
	var b, rest strings.Builder
	n := 0
	for i := 0; i < len(s); {
		if size := SequenceLength(s[i:]); size > 0 {
			b.WriteString(s[i : i+size])
			i += size
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		w := RuneWidth(r)
		if n+w > room {
			// Keep later escape sequences (a reset, say) but no more text.
			for i < len(s) {
				if size := SequenceLength(s[i:]); size > 0 {
					rest.WriteString(s[i : i+size])
					i += size
				} else {
					_, size := utf8.DecodeRuneInString(s[i:])
					i += size
				}
			}
			break
		}
		b.WriteString(s[i : i+size])
		n += w
		i += size
	}
	// The tail goes before the trailing escape sequences, so it shares the
	// clipped text's color.
	return b.String() + tail + rest.String()
}

// PadRight pads s with spaces to width cells. Text wider than width is
// returned unchanged.
func PadRight(s string, width int) string {
	if pad := width - Width(s); pad > 0 {
		return s + strings.Repeat(" ", pad)
	}
	return s
}

// PadLeft right-aligns s in width cells.
func PadLeft(s string, width int) string {
	if pad := width - Width(s); pad > 0 {
		return strings.Repeat(" ", pad) + s
	}
	return s
}

// Center centres s in width cells; an odd remainder goes on the right.
func Center(s string, width int) string {
	pad := width - Width(s)
	if pad <= 0 {
		return s
	}
	return strings.Repeat(" ", pad/2) + s + strings.Repeat(" ", pad-pad/2)
}

// Fit truncates s to width cells (no tail) and pads it to exactly width.
func Fit(s string, width int) string { return PadRight(Truncate(s, width, ""), width) }

// SequenceLength is the byte length of the escape sequence (CSI, OSC, APC,
// DCS, PM, SOS or a two-byte escape) at the start of s, or 0 if s does not
// start with ESC.
func SequenceLength(s string) int {
	if len(s) < 2 || s[0] != 0x1b {
		return 0
	}
	switch s[1] {
	case '[':
		for i := 2; i < len(s); i++ {
			if s[i] >= 0x40 && s[i] <= 0x7e {
				return i + 1
			}
		}
		return len(s)
	case ']', '_', 'P', '^', 'X':
		for i := 2; i < len(s); i++ {
			if s[i] == 0x07 && s[1] == ']' {
				return i + 1
			}
			if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
		}
		return len(s)
	}
	return 2
}
