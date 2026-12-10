package terminal

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"

	"github.com/pridkett/bbs-common/wrap"
)

// True-color styling is confined to the composer. Plain/no-color callers keep
// their preferences, and exiting restores the terminal's normal ANSI palette.
const (
	composerBase        = "\x1b[0;38;2;226;232;240;48;2;15;23;42m"
	composerMuted       = "\x1b[0;38;2;148;163;184;48;2;15;23;42m"
	composerAccent      = "\x1b[0;38;2;94;234;212;48;2;15;23;42m"
	composerTitle       = "\x1b[1;38;2;248;250;252;48;2;15;23;42m"
	composerWell        = "\x1b[0;38;2;226;232;240;48;2;22;32;50m"
	composerPlaceholder = "\x1b[0;38;2;100;116;139;48;2;22;32;50m"
	composerQuote       = "\x1b[0;38;2;125;211;252;48;2;22;32;50m"
	composerField       = "\x1b[0;38;2;241;245;249;48;2;30;41;59m"
	composerFieldActive = "\x1b[0;38;2;241;245;249;48;2;36;52;68m"
	composerButtonStyle = "\x1b[0;38;2;203;213;225;48;2;30;41;59m"
	composerPrimary     = "\x1b[1;38;2;15;23;42;48;2;94;234;212m"
	composerSelected    = "\x1b[0;38;2;248;250;252;48;2;51;86;109m"
	composerError       = "\x1b[0;38;2;253;164;175;48;2;15;23;42m"
	composerDanger      = "\x1b[0;38;2;254;202;202;48;2;88;28;45m"
	composerDim         = "\x1b[0;38;2;71;85;105;48;2;15;23;42m"
	composerPanel       = "\x1b[0;38;2;226;232;240;48;2;30;41;59m"
)

type composerGeometry struct{ left, width, bodyRow, height, subjectRow, subjectOffset, toolbarRow int }
type composerCell struct{ text, style string }
type composerCanvas struct {
	width, height int
	cells         []composerCell
}

func newComposerCanvas(width, height int) *composerCanvas {
	c := &composerCanvas{width: width, height: height, cells: make([]composerCell, width*height)}
	for i := range c.cells {
		c.cells[i] = composerCell{" ", composerBase}
	}
	return c
}
func (c *composerCanvas) fill(row, col, width, height int, style string) {
	for y := row; y < row+height; y++ {
		for x := col; x < col+width; x++ {
			if y >= 1 && y <= c.height && x >= 1 && x <= c.width {
				c.cells[(y-1)*c.width+x-1] = composerCell{" ", style}
			}
		}
	}
}
func (c *composerCanvas) put(row, col int, text, style string, width int) {
	x := col
	for _, r := range text {
		w := max(0, runewidth.RuneWidth(r))
		if w == 0 {
			if row >= 1 && row <= c.height && x > 1 && x <= c.width+1 {
				i := (row-1)*c.width + x - 2
				for i >= (row-1)*c.width && c.cells[i].text == "" {
					i--
				}
				if i >= (row-1)*c.width {
					c.cells[i].text += string(r)
				}
			}
			continue
		}
		if x+w > col+width || x+w-1 > c.width {
			break
		}
		if row >= 1 && row <= c.height && x >= 1 {
			c.cells[(row-1)*c.width+x-1] = composerCell{string(r), style}
			for n := 1; n < w; n++ {
				c.cells[(row-1)*c.width+x+n-1] = composerCell{"", style}
			}
		}
		x += w
	}
}
func (c *composerCanvas) row(n int) string {
	var b strings.Builder
	style := ""
	for _, cell := range c.cells[(n-1)*c.width : n*c.width] {
		if cell.style != style {
			b.WriteString(cell.style)
			style = cell.style
		}
		b.WriteString(cell.text)
	}
	b.WriteString(Reset)
	return b.String()
}

func (e *messageEditor) render() error {
	cols, rows := e.console.Profile.Cols, e.console.Profile.Rows
	c := newComposerCanvas(cols, rows)
	width := min(88, cols-4)
	left := (cols-width)/2 + 1
	buttons := e.buttons()
	buttonRows, used := 1, 0
	for _, button := range buttons {
		w := runewidth.StringWidth(button.label) + 4
		if used > 0 && used+w > width {
			buttonRows++
			used = 0
		}
		used += w + 2
	}
	g := composerGeometry{left: left, width: width, bodyRow: 9, subjectRow: 6, toolbarRow: rows - 2 - buttonRows}
	g.height = g.toolbarRow - g.bodyRow - 1
	e.geometry = g
	e.layout = e.body.layout(width - 4)
	p := e.layout.points[e.body.position]
	if e.followCaret && e.mode == "edit" {
		if p.row < e.top {
			e.top = p.row
		}
		if p.row >= e.top+g.height {
			e.top = p.row - g.height + 1
		}
	}
	e.top = min(max(0, e.top), max(0, len(e.layout.rows)-g.height))
	e.previewTop = min(max(0, e.previewTop), max(0, len(e.layout.rows)-g.height))
	e.hits = nil
	c.put(1, left, "RENEGADE  /  MESSAGES", composerMuted, width)
	closeLabel := " Esc  Close "
	c.put(1, cols-left-len(closeLabel)+2, closeLabel, composerButtonStyle, len(closeLabel))
	e.hits = append(e.hits, composerHit{1, cols - left - len(closeLabel) + 2, len(closeLabel), "close"})
	title := e.options.Title
	if e.mode == "preview" {
		title = "Preview"
	}
	c.put(3, left, title, composerTitle, width)
	status := e.status
	style := composerMuted
	if e.options.Checkpoint != nil && !e.dirty {
		status = "✓  Draft saved"
		style = composerAccent
	}
	if e.saveFailed {
		status = "!  Draft not saved"
		style = composerError
	}
	if width > 50 {
		c.put(3, left+width-runewidth.StringWidth(status), status, style, runewidth.StringWidth(status))
	}
	audience := e.options.Audience
	if e.options.Destination != "" {
		audience += "  /  " + e.options.Destination
	}
	if e.mode == "preview" && e.options.Author != "" {
		audience += "  ·  " + e.options.Author
	}
	c.put(4, left, Plain(audience), composerMuted, width)
	fieldStyle := composerField
	if e.focus == 0 && e.mode == "edit" {
		fieldStyle = composerFieldActive
	}
	c.fill(g.subjectRow, left, width, 1, fieldStyle)
	c.put(g.subjectRow, left+1, "Subject", fieldStyle, 8)
	subjectLeft := left + 10
	subjectWidth := width - 12
	subjectPoint := e.subject.layout(1000).points[e.subject.position]
	if subjectPoint.col >= subjectWidth {
		g.subjectOffset = subjectPoint.col - subjectWidth + 1
	}
	e.geometry.subjectOffset = g.subjectOffset
	x := 0
	for _, r := range e.subject.text {
		w := max(0, runewidth.RuneWidth(r))
		if x >= g.subjectOffset {
			c.put(g.subjectRow, subjectLeft+x-g.subjectOffset, string(r), fieldStyle, max(0, subjectWidth-x+g.subjectOffset))
		}
		x += w
	}
	if len(e.subject.text) == 0 {
		c.put(g.subjectRow, subjectLeft, "Give this a subject", fieldStyle, subjectWidth)
	}
	c.put(8, left, "MESSAGE", composerMuted, width)
	wordCount := len(strings.Fields(string(e.body.text)))
	stats := fmt.Sprintf("%d words", wordCount)
	if wordCount == 1 {
		stats = "1 word"
	}
	c.put(8, left+width-len(stats), stats, composerMuted, len(stats))
	c.fill(g.bodyRow, left, width, g.height, composerWell)
	visibleTop := e.top
	if e.mode == "preview" {
		visibleTop = e.previewTop
	}
	start, end := e.body.selection()
	for i, r := range e.body.text {
		point := e.layout.points[i]
		if r == '\n' || point.row < visibleTop || point.row >= visibleTop+g.height {
			continue
		}
		textStyle := composerWell
		if strings.HasPrefix(strings.TrimSpace(e.layout.rows[point.row]), ">") {
			textStyle = composerQuote
		}
		if e.mode == "edit" && i >= start && i < end {
			textStyle = composerSelected
		}
		c.put(g.bodyRow+point.row-visibleTop, left+2+point.col, string(r), textStyle, width-4-point.col)
	}
	if len(e.body.text) == 0 {
		c.put(g.bodyRow, left+2, "Start a conversation...", composerPlaceholder, width-4)
	}
	if len(e.layout.rows) > g.height {
		position := visibleTop * max(0, g.height-1) / max(1, len(e.layout.rows)-g.height)
		for n := 0; n < g.height; n++ {
			mark := "│"
			if n == position {
				mark = "┃"
			}
			c.put(g.bodyRow+n, left+width-1, mark, composerPlaceholder, 1)
		}
	}
	row, col := g.toolbarRow, left
	for i, button := range buttons {
		label := "  " + button.label + "  "
		w := runewidth.StringWidth(label)
		if col > left && col+w > left+width {
			row++
			col = left
		}
		buttonStyle := composerButtonStyle
		if button.primary {
			buttonStyle = composerPrimary
		}
		if e.focus == i+2 && e.mode != "menu" {
			label = "› " + button.label + " ‹"
			buttonStyle = composerSelected
		}
		c.put(row, col, label, buttonStyle, w)
		e.hits = append(e.hits, composerHit{row, col, w, button.command})
		col += w + 2
	}
	var noticeLines []string
	if e.notice != "" {
		noticeLines = wrap.Text(Plain(e.notice), width)
		for n, line := range noticeLines {
			if n < 2 {
				c.put(rows-2+n, left, line, composerAccent, width)
			}
		}
	}
	verb := "post"
	if strings.HasPrefix(e.options.ActionLabel, "Send") {
		verb = "send"
	}
	if strings.HasPrefix(e.options.ActionLabel, "Save") {
		verb = "save"
	}
	if e.options.ActionLabel == "Continue" {
		verb = "continue"
	}
	hint := "Tab focus  Ctrl+Enter " + verb + "  Ctrl+S save draft  F1 help"
	if !e.options.AllowLater {
		hint = "Tab focus  Ctrl+Enter " + verb + "  Ctrl+S " + verb + "  F1 help"
	}
	if width < 62 {
		hint = "Tab focus  F2 " + verb + "  Esc close"
	}
	if e.mode == "preview" {
		hint = "Read as your audience will. Esc returns to writing."
	}
	if len(noticeLines) < 2 {
		c.put(rows-1, left, hint, composerMuted, width)
	}
	location := fmt.Sprintf("Ln %d, Col %d", 1+strings.Count(string(e.body.text[:e.body.position]), "\n"), p.col+1)
	if e.overwrite {
		location += "  Overwrite"
	}
	footer := fmt.Sprintf("%d characters", utf8.RuneCountInString(string(e.body.text)))
	if width < 51 {
		footer = e.status
	}
	if e.body.size > e.body.limit*9/10 {
		footer = fmt.Sprintf("%d / %d bytes", e.body.size, e.body.limit)
	}
	c.put(rows, left, footer, composerMuted, width)
	if width > 51 {
		c.put(rows, left+width-len(location), location, composerMuted, len(location))
	}
	if e.mode == "menu" || e.mode == "help" || e.mode == "discard" {
		e.dialog(c)
	}
	var frame strings.Builder
	selection := ""
	if e.mode == "edit" {
		selected := e.body
		if e.focus == 0 {
			selected = e.subject
		}
		start, end := selected.selection()
		selection = string(selected.text[start:end])
	}
	if selection != e.lastSelection {
		payload, _ := json.Marshal(selection)
		frame.WriteString("\x1b]777;RGEDITOR;selection;" + string(payload) + "\x07")
		e.lastSelection = selection
	}
	if e.clipboardPending {
		frame.WriteString("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(e.clipboard)) + "\x07")
		e.clipboardPending = false
	}
	frame.WriteString("\x1b[?25l")
	for n := 1; n <= rows; n++ {
		line := c.row(n)
		if e.lastRows[n] != line {
			fmt.Fprintf(&frame, "\x1b[%d;1H%s", n, line)
			e.lastRows[n] = line
		}
	}
	if e.mode == "edit" && e.focus == 0 {
		fmt.Fprintf(&frame, "\x1b[%d;%dH\x1b[?25h", g.subjectRow, subjectLeft+subjectPoint.col-g.subjectOffset)
	} else if e.mode == "edit" && e.focus == 1 && p.row >= e.top && p.row < e.top+g.height {
		fmt.Fprintf(&frame, "\x1b[%d;%dH\x1b[?25h", g.bodyRow+p.row-e.top, left+2+p.col)
	}
	return e.write(frame.String())
}

func (e *messageEditor) menuCommands() []composerButton {
	commands := []composerButton{{"Keep writing", "edit", false}}
	if e.options.AllowLater {
		commands = append(commands, composerButton{"Save draft & close", "keep", false})
	}
	return append(commands, composerButton{"Keyboard shortcuts", "help", false}, composerButton{"Use line editor", "line", false}, composerButton{"Discard draft", "discard", false})
}

func (e *messageEditor) dialog(c *composerCanvas) {
	for i := range c.cells {
		c.cells[i].style = composerDim
	}
	e.hits = nil
	width := min(60, c.width-4)
	left := (c.width-width)/2 + 1
	height := len(e.menuCommands()) + 6
	if e.mode == "help" {
		height = min(17, c.height-2)
	}
	if e.mode == "discard" {
		height = 9
	}
	top := (c.height-height)/2 + 1
	c.fill(top, left, width, height, composerPanel)
	put := func(row int, text, style string) { c.put(top+row, left+2, text, style, width-4) }
	if e.mode == "help" {
		put(1, "Keyboard shortcuts", composerPanel)
		put(2, "EDITOR HELP · Esc or Enter returns", composerPanel)
		lines := []string{"Tab / Shift+Tab   Move between fields and actions", "Ctrl+Enter / F2   Post or send this message", "Ctrl+S / F3       Save draft without posting", "F4               Preview / return to writing", "Ctrl+Z / Ctrl+Y   Undo / redo", "Shift+arrows      Select text to replace or delete", "Ctrl+C / Ctrl+X   Copy / cut selected text", "Ctrl+Left/Right   Move by word", "Ctrl+W           Delete previous word", "Ctrl+K           Delete current line", "Home / End       Start / end of line", "Shift+mouse      Select terminal text to copy"}
		if !e.options.AllowLater {
			lines[2] = "Ctrl+S           Finish this composition"
		}
		for i, line := range lines {
			if i+4 < height-1 {
				put(i+4, line, composerPanel)
			}
		}
		e.hits = append(e.hits, composerHit{top + height - 1, left, width, "edit"})
		return
	}
	if e.mode == "discard" {
		put(1, "Discard this draft?", composerPanel)
		put(3, "This removes the saved draft and your changes.", composerPanel)
		if !e.options.AllowLater {
			put(3, "Your changes will be lost.", composerPanel)
		}
		labels := []string{" Keep writing ", " Discard draft "}
		for i, label := range labels {
			style := composerPanel
			if i == e.menuFocus {
				style = composerSelected
			}
			if i == 1 {
				style = composerDanger
			}
			row := top + 5 + i
			c.put(row, left+2, label, style, width-4)
			command := "edit"
			if i == 1 {
				command = "confirm-discard"
			}
			e.hits = append(e.hits, composerHit{row, left + 2, width - 4, command})
		}
		return
	}
	put(1, "Close this message?", composerPanel)
	message := "Your changes stay here while you write."
	if e.options.Checkpoint != nil && !e.dirty {
		message = "Your draft is saved. You can finish it later."
	}
	if e.saveFailed {
		message = "Draft not saved. Keep writing or retry the save."
	}
	put(2, message, composerPanel)
	for i, button := range e.menuCommands() {
		style := composerPanel
		if i == e.menuFocus {
			style = composerSelected
		}
		if button.command == "discard" {
			style = composerDanger
		}
		row := top + 4 + i
		c.fill(row, left+2, width-4, 1, style)
		c.put(row, left+3, button.label, style, width-6)
		e.hits = append(e.hits, composerHit{row, left + 2, width - 4, button.command})
	}
}
