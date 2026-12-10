// Package wrap breaks text into lines that fit a terminal: on word boundaries,
// by display width, with ANSI escape sequences taking no room. It handles
// UTF-8 text and raw CP437 bytes alike, so a BBS and its door games wrap the
// same way.
//
// Words longer than a line are split where they must be. Existing line
// breaks are kept. A color set before a break is set again at the start of
// the next line, so each line can be drawn on its own, such as inside a box.
package wrap

import (
	"strings"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"

	"github.com/pridkett/bbs-common/cp437"
)

// cells measures runes as a Western terminal does: box drawing and other
// East Asian ambiguous characters are one cell wide.
var cells = func() *runewidth.Condition {
	c := runewidth.NewCondition()
	c.EastAsianWidth = false
	return c
}()

// Text wraps UTF-8 text to width cells and returns its lines. Spaces at a
// break are dropped; spaces that indent a paragraph are kept. Tabs count as
// one space. A width below one is treated as one.
func Text(s string, width int) []string {
	width = max(1, width)
	var lines []string
	w := wrapper{width: width, emit: func(line string) { lines = append(lines, line) }}
	for _, paragraph := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		w.paragraph(paragraph)
	}
	return lines
}

// CP437 wraps CP437 bytes to width cells. Every printable byte is one cell.
func CP437(b []byte, width int) [][]byte {
	lines := Text(cp437.Decode(b), width)
	out := make([][]byte, len(lines))
	for i, line := range lines {
		out[i] = cp437.Encode(line)
	}
	return out
}

// Width is the display width of s in cells, ignoring escape sequences.
func Width(s string) int {
	n := 0
	for i := 0; i < len(s); {
		if size := sequenceLength(s[i:]); size > 0 {
			i += size
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		n += cells.RuneWidth(r)
		i += size
	}
	return n
}

type token struct {
	text  string
	width int
	seq   bool
}

type wrapper struct {
	width  int
	emit   func(string)
	line   strings.Builder
	used   int    // Cells on the current line.
	active string // SGR sequences in effect since the last reset.
	word   []token
	wordW  int
	spaces int // Spaces waiting between the line and the word.
}

func (w *wrapper) paragraph(s string) {
	for i := 0; i < len(s); {
		if size := sequenceLength(s[i:]); size > 0 {
			w.word = append(w.word, token{text: s[i : i+size], seq: true})
			i += size
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r == ' ' || r == '\t' {
			w.flushWord()
			w.spaces++
			continue
		}
		width := cells.RuneWidth(r)
		w.word = append(w.word, token{text: string(r), width: width})
		w.wordW += width
	}
	w.flushWord()
	w.endLine()
}

// flushWord places the pending word after any pending spaces, starting a new
// line first when it does not fit.
func (w *wrapper) flushWord() {
	if len(w.word) == 0 {
		return
	}
	if w.used > 0 && w.used+w.spaces+w.wordW > w.width {
		w.endLine()
	} else if w.spaces > 0 && w.used+w.spaces < w.width {
		w.line.WriteString(strings.Repeat(" ", w.spaces))
		w.used += w.spaces
	} else if w.spaces > 0 {
		w.endLine()
	}
	w.spaces = 0
	for _, t := range w.word {
		if !t.seq && w.used > 0 && w.used+t.width > w.width {
			w.endLine()
		}
		w.put(t)
	}
	w.word, w.wordW = w.word[:0], 0
}

func (w *wrapper) put(t token) {
	w.line.WriteString(t.text)
	w.used += t.width
	if t.seq && strings.HasPrefix(t.text, "\x1b[") && strings.HasSuffix(t.text, "m") {
		if t.text == "\x1b[m" || t.text == "\x1b[0m" {
			w.active = ""
		} else {
			w.active += t.text
		}
	}
}

func (w *wrapper) endLine() {
	w.emit(w.line.String())
	w.line.Reset()
	w.line.WriteString(w.active)
	w.used = 0
}

// sequenceLength returns the length of the escape sequence at the start of s,
// or 0 when s does not start with one. CSI, OSC, APC, DCS, PM and SOS strings
// and two-byte escapes are recognized; an unterminated one runs to the end.
func sequenceLength(s string) int {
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
