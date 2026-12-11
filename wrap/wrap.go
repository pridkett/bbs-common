// Package wrap breaks UTF-8 text into lines that fit a terminal: on word
// boundaries, by display width (package cells), with ANSI escape sequences
// taking no room, so a BBS and its door games wrap the same way.
//
// Words longer than a line are split where they must be. Existing line
// breaks are kept. A color set before a break is set again at the start of
// the next line, so each line can be drawn on its own, such as inside a box.
package wrap

import (
	"strings"
	"unicode/utf8"

	"github.com/pridkett/bbs-common/cells"
	"github.com/pridkett/bbs-common/cp437"
)

// Text wraps UTF-8 text to width cells and returns its lines. Spaces at a
// break are dropped; spaces that indent a paragraph are kept. Tabs count as
// one space. A width below one is treated as one.
func Text(s string, width int) []string {
	width = max(1, width)
	var lines []string
	w := wrapper{width: width, runeWidth: cells.RuneWidth, space: 1, emit: func(line string) { lines = append(lines, line) }}
	for _, paragraph := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		w.paragraph(paragraph)
	}
	return lines
}

// Measure wraps text to width units, where runeWidth gives each rune's width
// in the same units, such as a font's pixel advance. A space is as wide as
// runeWidth(' '). Escape sequences take no room. It breaks lines the same way
// as Text, so a pixel renderer and a terminal renderer agree on paragraphs.
func Measure(s string, width int, runeWidth func(rune) int) []string {
	width = max(1, width)
	var lines []string
	w := wrapper{width: width, runeWidth: runeWidth, space: max(0, runeWidth(' ')),
		emit: func(line string) { lines = append(lines, line) }}
	for _, paragraph := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		w.paragraph(paragraph)
	}
	return lines
}

// CP437 wraps CP437 bytes to width cells. Every printable byte is one cell.
//
// Deprecated: decode legacy bytes with cp437.Decode and use Text.
func CP437(b []byte, width int) [][]byte {
	lines := Text(cp437.Decode(b), width)
	out := make([][]byte, len(lines))
	for i, line := range lines {
		out[i] = cp437.Encode(line)
	}
	return out
}

// Width is the display width of s in cells, ignoring escape sequences.
func Width(s string) int { return cells.Width(s) }

type token struct {
	text  string
	width int
	seq   bool
}

type wrapper struct {
	width     int
	runeWidth func(rune) int
	space     int // the width of one space
	emit      func(string)
	line      strings.Builder
	used      int    // Cells on the current line.
	active    string // SGR sequences in effect since the last reset.
	word      []token
	wordW     int
	spaces    int // Spaces waiting between the line and the word.
}

func (w *wrapper) paragraph(s string) {
	for i := 0; i < len(s); {
		if size := cells.SequenceLength(s[i:]); size > 0 {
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
		width := w.runeWidth(r)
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
	gap := w.spaces * w.space
	if w.used > 0 && w.used+gap+w.wordW > w.width {
		w.endLine()
	} else if w.spaces > 0 && w.used+gap < w.width {
		w.line.WriteString(strings.Repeat(" ", w.spaces))
		w.used += gap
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
