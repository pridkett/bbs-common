package terminal

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

type EditorAction int

const (
	EditorLine EditorAction = iota
	EditorSave
	EditorDiscard
	EditorLater
)

type TextEditorOptions struct {
	AllowLater                                        bool
	Title, Audience, Destination, Author, ActionLabel string
	Checkpoint                                        func(context.Context, EditorDocument) error
	AutosaveDelay                                     time.Duration
	IdleTimeout                                       time.Duration
	ReadOnlySubject                                   bool
}

type EditorDocument struct{ Subject, Body string }

type textSnapshot struct {
	text     []rune
	position int
	anchor   int
}
type textBuffer struct {
	text                        []rune
	position, size, limit, goal int
	history                     []textSnapshot
	redoHistory                 []textSnapshot
	anchor                      int
	coalesce                    bool
	lastType                    time.Time
}
type textPoint struct{ row, col int }
type textLayout struct {
	rows   []string
	points []textPoint
}

func newTextBuffer(initial string, limit int) *textBuffer {
	r := []rune(initial)
	return &textBuffer{text: r, position: len(r), size: len(initial), limit: limit, goal: -1, anchor: -1}
}
func (b *textBuffer) remember() {
	if b.coalesce && !b.lastType.IsZero() && time.Since(b.lastType) < 750*time.Millisecond {
		b.lastType = time.Now()
		b.redoHistory = nil
		return
	}
	if len(b.history) == 128 {
		b.history = b.history[1:]
	}
	b.history = append(b.history, b.snapshot())
	b.redoHistory = nil
	b.lastType = time.Time{}
	if b.coalesce {
		b.lastType = time.Now()
	}
	b.goal = -1
}
func (b *textBuffer) snapshot() textSnapshot {
	return textSnapshot{append([]rune(nil), b.text...), b.position, b.anchor}
}
func (b *textBuffer) selection() (int, int) {
	if b.anchor < 0 {
		return b.position, b.position
	}
	return min(b.position, b.anchor), max(b.position, b.anchor)
}
func (b *textBuffer) move(position int, selecting bool) {
	if selecting && b.anchor < 0 {
		b.anchor = b.position
	}
	if !selecting {
		b.anchor = -1
	}
	b.position = min(max(0, position), len(b.text))
	b.lastType = time.Time{}
	b.goal = -1
}
func (b *textBuffer) word(direction int, selecting bool) {
	p := b.position
	if direction < 0 {
		for p > 0 && unicode.IsSpace(b.text[p-1]) {
			p--
		}
		for p > 0 && !unicode.IsSpace(b.text[p-1]) {
			p--
		}
	} else {
		for p < len(b.text) && !unicode.IsSpace(b.text[p]) {
			p++
		}
		for p < len(b.text) && unicode.IsSpace(b.text[p]) {
			p++
		}
	}
	b.move(p, selecting)
}
func (b *textBuffer) insert(s string) bool {
	start, end := b.selection()
	if b.size-len(string(b.text[start:end]))+len(s) > b.limit {
		return false
	}
	b.remember()
	r := []rune(s)
	tail := append([]rune(nil), b.text[end:]...)
	b.size += len(s) - len(string(b.text[start:end]))
	b.text = append(append(b.text[:start], r...), tail...)
	b.position = start + len(r)
	b.anchor = -1
	return true
}
func (b *textBuffer) remove(back bool) {
	start, end := b.selection()
	if start != end {
		b.erase(start, end)
		return
	}
	i := b.position
	if back {
		i--
	}
	if i < 0 || i >= len(b.text) {
		return
	}
	b.remember()
	b.anchor = -1
	b.size -= utf8.RuneLen(b.text[i])
	b.text = append(b.text[:i], b.text[i+1:]...)
	if back {
		b.position--
	}
}

func (b *textBuffer) erase(start, end int) {
	if start == end {
		return
	}
	b.remember()
	b.size -= len(string(b.text[start:end]))
	b.text = append(b.text[:start], b.text[end:]...)
	b.position = start
	b.anchor = -1
}

func (b *textBuffer) deleteLine() {
	start, end := b.position, b.position
	for start > 0 && b.text[start-1] != '\n' {
		start--
	}
	for end < len(b.text) && b.text[end] != '\n' {
		end++
	}
	if end < len(b.text) {
		end++
	} else if start > 0 {
		start--
	}
	b.erase(start, end)
}

func (b *textBuffer) deleteWord() {
	end := b.position
	for end < len(b.text) && unicode.IsSpace(b.text[end]) {
		end++
	}
	for end < len(b.text) && !unicode.IsSpace(b.text[end]) {
		end++
	}
	b.erase(b.position, end)
}

func (b *textBuffer) typeText(s string, overwrite bool) bool {
	start, end := b.selection()
	if !overwrite || start != end || b.position == len(b.text) || b.text[b.position] == '\n' {
		return b.insert(s)
	}
	oldSize := utf8.RuneLen(b.text[b.position])
	if b.size-oldSize+len(s) > b.limit {
		return false
	}
	b.remember()
	b.text[b.position] = []rune(s)[0]
	b.position++
	b.size += len(s) - oldSize
	return true
}
func (b *textBuffer) undo() {
	if len(b.history) == 0 {
		return
	}
	s := b.history[len(b.history)-1]
	b.redoHistory = append(b.redoHistory, b.snapshot())
	b.history = b.history[:len(b.history)-1]
	b.restore(s)
}
func (b *textBuffer) restore(s textSnapshot) {
	b.text, b.position, b.anchor, b.goal = s.text, s.position, s.anchor, -1
	b.size = len(string(b.text))
	b.lastType = time.Time{}
}
func (b *textBuffer) redo() {
	if len(b.redoHistory) == 0 {
		return
	}
	s := b.redoHistory[len(b.redoHistory)-1]
	b.redoHistory = b.redoHistory[:len(b.redoHistory)-1]
	b.history = append(b.history, b.snapshot())
	b.restore(s)
}
func (b *textBuffer) layout(width int) textLayout {
	l := textLayout{points: make([]textPoint, len(b.text)+1)}
	var row strings.Builder
	col := 0
	flush := func() { l.rows = append(l.rows, row.String()); row.Reset(); col = 0 }
	for i, r := range b.text {
		if r == '\n' {
			flush()
			l.points[i+1] = textPoint{len(l.rows), 0}
			continue
		}
		w := max(0, runewidth.RuneWidth(r))
		// Wrap whole words when they fit on a fresh row. Long unbroken words
		// still wrap by cell; the stored text never gains artificial newlines.
		if col > 0 && !unicode.IsSpace(r) && i > 0 && unicode.IsSpace(b.text[i-1]) {
			wordWidth := 0
			for j := i; j < len(b.text) && !unicode.IsSpace(b.text[j]) && wordWidth <= width; j++ {
				wordWidth += max(0, runewidth.RuneWidth(b.text[j]))
			}
			if wordWidth <= width && col+wordWidth > width {
				flush()
			}
		}
		if col+w > width && col > 0 {
			if r == ' ' {
				// A wrap delimiter stays in storage without appearing as an
				// accidental indent on the next display row.
				l.points[i] = textPoint{len(l.rows), col}
				flush()
				l.points[i+1] = textPoint{len(l.rows), 0}
				continue
			}
			flush()
		}
		l.points[i] = textPoint{len(l.rows), col}
		row.WriteRune(r)
		col += w
		l.points[i+1] = textPoint{len(l.rows), col}
	}
	l.rows = append(l.rows, row.String())
	return l
}
func (b *textBuffer) vertical(l textLayout, delta int) {
	p := l.points[b.position]
	if b.goal < 0 {
		b.goal = p.col
	}
	target := min(max(0, p.row+delta), len(l.rows)-1)
	best := -1
	for i, p := range l.points {
		if p.row == target && (best < 0 || p.col <= b.goal) {
			best = i
		}
		if p.row == target && p.col >= b.goal {
			break
		}
	}
	if best >= 0 {
		b.position = best
	}
}
func (b *textBuffer) edge(end bool) {
	b.goal = -1
	if end {
		for b.position < len(b.text) && b.text[b.position] != '\n' {
			b.position++
		}
	} else {
		for b.position > 0 && b.text[b.position-1] != '\n' {
			b.position--
		}
	}
}

// EditText is the text-only entry point. The message composer uses EditMessage
// so its subject, audience and durable draft state remain in the same screen.
func (c *Console) EditText(ctx context.Context, subject, initial string, maxBytes int, alerts <-chan Notification) (string, EditorAction, error) {
	return c.EditTextWithOptions(ctx, subject, initial, maxBytes, TextEditorOptions{}, alerts)
}
func (c *Console) EditTextWithOptions(ctx context.Context, subject, initial string, maxBytes int, options TextEditorOptions, alerts <-chan Notification) (string, EditorAction, error) {
	options.ReadOnlySubject = true
	document, action, err := c.EditMessage(ctx, EditorDocument{Subject: subject, Body: initial}, maxBytes, options, alerts)
	return document.Body, action, err
}
