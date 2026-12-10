package terminal

import (
	"fmt"
	"strings"

	"github.com/mattn/go-runewidth"
)

// Dialog drawing and hit testing share terminal-cell geometry. Rects here are
// local to the panel; the origin is one-based like SGR mouse coordinates.
type formView struct {
	colors                         ColorProfile
	left, top, width, height, page int
	labelWidth, valueX, valueWidth int
	buttons                        [2]Rect
}

type formChoicePopup struct {
	selected, offset int
	query            string
}

func newFormView(profile Profile, fields int) formView {
	width, height := min(78, profile.Cols-4), min(fields+12, profile.Rows-2)
	label := min(24, (width-8)/3)
	v := formView{left: (profile.Cols-width)/2 + 1, top: (profile.Rows-height)/2 + 1, width: width, height: height, page: height - 12, labelWidth: label, valueX: label + 4}
	v.valueWidth = width - v.valueX - 3
	x := (width - 28) / 2
	v.buttons = [2]Rect{{X: x, Y: height - 5, Width: 12, Height: 3}, {X: x + 16, Y: height - 5, Width: 12, Height: 3}}
	return v
}

func inFormRect(r Rect, x, y int) bool {
	return x >= r.X && x < r.X+r.Width && y >= r.Y && y < r.Y+r.Height
}
func (v formView) contains(x, y int) bool {
	return inFormRect(Rect{Width: v.width, Height: v.height}, x-v.left, y-v.top)
}
func (v formView) hit(x, y, offset, fields int) int {
	x, y = x-v.left, y-v.top
	for i, b := range v.buttons {
		if inFormRect(b, x, y) {
			return fields + i
		}
	}
	if x > 0 && x < v.width-1 && y >= 3 && y < 3+v.page {
		i := offset + y - 3
		if i < fields {
			return i
		}
	}
	return -1
}
func (v formView) popupBounds(focus, offset, options int) Rect {
	height := min(8, options) + 2
	y := 3 + focus - offset + 1
	if y+height > v.height-1 {
		y = max(1, 3+focus-offset-height)
	}
	if options > 12 {
		return Rect{X: 2, Y: y, Width: v.width - 4, Height: height}
	}
	return Rect{X: v.valueX - 1, Y: y, Width: v.valueWidth + 2, Height: height}
}

func formStyle(fg, bg int) Style { return Style{Foreground: ansi16RGB[fg], Background: ansi16RGB[bg]} }
func formDisplayValue(f FormField, value string) string {
	if f.Secret {
		return strings.Repeat("*", len([]rune(value)))
	}
	return value
}
func formPlace(b *strings.Builder, x, y int, canvas *Canvas) {
	for row, line := range strings.Split(canvas.Render(), "\r\n") {
		fmt.Fprintf(b, "\x1b[%d;%dH%s", y+row, x, line)
	}
}

func (v formView) render(o FormOptions, values FormValues, focus, hover, offset, cursor int, replace bool, status string, popup *formChoicePopup) string {
	normal := Style{Foreground: RGB(230, 241, 252), Background: RGB(18, 28, 44)}
	if o.Emphasized {
		normal.Background = RGB(29, 48, 96)
	}
	label := Style{Foreground: RGB(125, 222, 227), Background: normal.Background}
	input := Style{Foreground: normal.Foreground, Background: RGB(38, 58, 81)}
	selected := Style{Foreground: RGB(10, 25, 38), Background: RGB(131, 231, 220), Bold: true}
	hovered := Style{Foreground: RGB(15, 26, 39), Background: RGB(193, 218, 239)}
	button := Style{Foreground: normal.Foreground, Background: RGB(50, 81, 124)}
	frame := label
	dividerLeft, dividerRight := "├", "┤"
	if o.Emphasized {
		frame.Foreground = RGB(255, 210, 137)
		dividerLeft, dividerRight = "╟", "╢"
	}
	title := frame
	title.Bold = true
	panel, _ := NewCanvas(v.width, v.height, v.colors, normal)
	_ = panel.Panel(Rect{Width: v.width, Height: v.height}, o.Title, PanelTheme{Frame: frame, Shadow: frame, Title: title, DoubleLine: o.Emphasized})
	panel.Text(2, 1, runewidth.Truncate(Plain(o.Detail), v.width-4, "…"), label)
	caret := 0
	for row := 0; row < v.page; row++ {
		i := offset + row
		if i >= len(o.Fields) {
			break
		}
		f := o.Fields[i]
		text := formDisplayValue(f, values[f.ID])
		active := i == focus
		if !f.Secret && (len(f.Options) > 0 && !f.EditableOptions || !active || replace) {
			text = f.optionLabel(text)
		}
		if active && (len(f.Options) == 0 || f.EditableOptions && !replace) {
			text, caret = formWindow(text, cursor, v.valueWidth)
		}
		marker := " "
		if active {
			marker = "›"
		}
		panel.Text(1, row+3, marker, label)
		fieldLabel := Plain(f.Label)
		if f.Required {
			fieldLabel += " *"
		}
		panel.Text(2, row+3, runewidth.Truncate(fieldLabel, v.labelWidth, "…"), label)
		style := input
		if active {
			style = selected
		} else if i == hover {
			style = hovered
		}
		panel.Fill(Rect{X: v.valueX - 1, Y: row + 3, Width: v.valueWidth + 2, Height: 1}, style)
		first, last := "│", "│"
		if len(f.Options) > 0 {
			first, last = "◀", "▼"
			if f.EditableOptions {
				first = "│"
			}
		}
		panel.Text(v.valueX-1, row+3, first, style)
		panel.Text(v.valueX, row+3, runewidth.Truncate(text, v.valueWidth, ""), style)
		panel.Text(v.valueX+v.valueWidth, row+3, last, style)
	}
	if offset > 0 {
		panel.Text(v.width-1, 3, "▲", label)
	}
	if offset+v.page < len(o.Fields) {
		panel.Text(v.width-1, v.page+2, "▼", label)
	}
	help := "Click a button or press Enter to select"
	if focus < len(o.Fields) {
		f := o.Fields[focus]
		help = f.Help
		if help == "" {
			help = "Type to replace · Click to position cursor · Ctrl-U clears"
		}
		if f.EditableOptions && len(f.Options) > 0 {
			help = "Type a value or choose with ▼ / F4. " + f.Help
		} else if len(f.Options) > 0 {
			help = "Click ▼ or F4 to choose · Left/Right cycle. " + f.Help
		}
		help = fmt.Sprintf("%d/%d  %s", focus+1, len(o.Fields), help)
	}
	if popup != nil {
		help = "Type to find · ↑/↓ Move · Enter Select · Esc Close"
		if popup.query != "" {
			help = "Find: " + popup.query + " · Enter Select · Esc Close"
		}
	}
	panel.Text(2, v.height-8, runewidth.Truncate(Plain(help), v.width-4, "…"), label)
	panel.Text(2, v.height-7, runewidth.Truncate(Plain(status), v.width-4, "…"), Style{Foreground: RGB(255, 180, 132), Background: normal.Background})
	panel.Text(0, v.height-6, dividerLeft+strings.Repeat("─", v.width-2)+dividerRight, frame)
	for i, rect := range v.buttons {
		style := button
		if focus == len(o.Fields)+i {
			style = selected
		} else if hover == len(o.Fields)+i {
			style = hovered
		}
		panel.Fill(rect, style)
		_ = panel.Panel(rect, "", PanelTheme{Frame: style, Shadow: style})
		text := []string{"Save", "Cancel"}[i]
		if focus == len(o.Fields)+i {
			text = "› " + text + " ‹"
		}
		panel.Text(rect.X+(rect.Width-runewidth.StringWidth(text))/2, rect.Y+1, text, style)
	}
	hint := "Tab Move · Ctrl-S Save · Esc Cancel"
	if v.width < 50 {
		hint = "Tab Move  Ctrl-S Save  Esc Cancel"
	}
	panel.Text(2, v.height-2, runewidth.Truncate(hint, v.width-4, ""), label)
	var b strings.Builder
	shadow := formStyle(8, 0).SGR(v.colors)
	b.WriteString("\x1b[?25l")
	// A two-cell shadow fits inside the screen margin reserved by newFormView.
	for row := 1; row <= v.height; row++ {
		fmt.Fprintf(&b, "\x1b[%d;%dH%s░░", v.top+row, v.left+v.width, shadow)
	}
	fmt.Fprintf(&b, "\x1b[%d;%dH%s%s", v.top+v.height, v.left+2, shadow, strings.Repeat("░", v.width-2))
	formPlace(&b, v.left, v.top, panel)
	if popup != nil {
		options := o.Fields[focus].Options
		r := v.popupBounds(focus, offset, len(options))
		page := r.Height - 2
		if popup.selected < popup.offset {
			popup.offset = popup.selected
		}
		if popup.selected >= popup.offset+page {
			popup.offset = popup.selected - page + 1
		}
		list, _ := NewCanvas(r.Width, r.Height, v.colors, input)
		caption := "Type to find"
		if popup.query != "" {
			caption = "Find: " + popup.query
		}
		_ = list.Panel(Rect{Width: r.Width, Height: r.Height}, caption, PanelTheme{Frame: label, Shadow: label, Title: title})
		for row := 0; row < page; row++ {
			index := popup.offset + row
			if index >= len(options) {
				break
			}
			style := input
			prefix := "  "
			if index == popup.selected {
				style = selected
				prefix = "› "
			}
			list.Fill(Rect{X: 1, Y: row + 1, Width: r.Width - 2, Height: 1}, style)
			text := o.Fields[focus].optionLabel(options[index])
			if text == "" {
				text = "(empty)"
			}
			list.Text(1, row+1, runewidth.Truncate(prefix+text, r.Width-2, "…"), style)
		}
		if popup.offset > 0 {
			list.Text(r.Width-1, 1, "▲", label)
		}
		if popup.offset+page < len(options) {
			list.Text(r.Width-1, r.Height-2, "▼", label)
		}
		formPlace(&b, v.left+r.X, v.top+r.Y, list)
	} else if focus < len(o.Fields) && (len(o.Fields[focus].Options) == 0 || o.Fields[focus].EditableOptions && !replace) {
		fmt.Fprintf(&b, "\x1b[%d;%dH\x1b[?25h", v.top+3+focus-offset, v.left+v.valueX+caret)
	}
	b.WriteString(Reset)
	return b.String()
}

// Map a click in the visible window to a rune insertion point. Secret fields
// are measured as mask characters so their actual glyph widths stay private.
func formCursorAt(value string, cursor, width, column int) int {
	runes := []rune(value)
	start, _ := formWindowStart(runes, cursor, width)
	cell := 0
	for i := start; i < len(runes); i++ {
		w := max(0, runewidth.RuneWidth(runes[i]))
		if w > 0 && column < cell+w {
			return i
		}
		cell += w
	}
	return len(runes)
}
