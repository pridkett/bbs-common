// Package lightbar is the navigation model behind a BBS lightbar menu: a
// highlighted bar that moves over choices with the arrow keys, pages, mouse
// and typed shortcuts. It draws nothing, so a board and a door game can
// render their own look while choices move the same way.
//
// A Bar lays its slots out in columns of Height rows; Columns columns make one
// page. A slot that is not selectable, such as a heading or a disabled item,
// is skipped by the bar.
package lightbar

import (
	"strings"

	"github.com/pridkett/bbs-common/input"
)

// Bar tracks the highlighted slot of a lightbar.
type Bar struct {
	// Selectable reports whether each slot can hold the bar. Its length is
	// the number of slots.
	Selectable []bool
	// Height is the number of rows in a column; zero means all slots.
	Height int
	// Columns is the number of columns on a page; zero means one.
	Columns int
	// Wrap moves from the last selectable slot to the first, and back.
	Wrap bool
	// Selected is the highlighted slot, or -1 before anything is chosen.
	Selected int
}

// New returns a bar over slots with the first selectable slot at or after
// initial highlighted. Pass -1 to start with nothing highlighted.
func New(selectable []bool, initial int) *Bar {
	b := &Bar{Selectable: selectable, Selected: -1}
	if initial >= 0 {
		b.seek(min(initial, len(selectable)-1), 1)
	}
	return b
}

func (b *Bar) height() int {
	if b.Height <= 0 {
		return max(1, len(b.Selectable))
	}
	return b.Height
}

func (b *Bar) columns() int { return max(1, b.Columns) }

// PageSize is the number of slots on one page.
func (b *Bar) PageSize() int { return b.height() * b.columns() }

// Page is the index of the page holding the bar; 0 when nothing is selected.
func (b *Bar) Page() int { return max(0, b.Selected) / b.PageSize() }

// seek highlights the first selectable slot from start in direction step and
// reports whether it found one. The bar does not move otherwise.
func (b *Bar) seek(start, step int) bool {
	for n := start; n >= 0 && n < len(b.Selectable); n += step {
		if b.Selectable[n] {
			b.Selected = n
			return true
		}
	}
	return false
}

// Next moves to the following selectable slot.
func (b *Bar) Next() {
	if !b.seek(b.Selected+1, 1) && b.Wrap {
		b.seek(0, 1)
	}
}

// Previous moves to the preceding selectable slot. With nothing selected it
// starts from the end.
func (b *Bar) Previous() {
	start := b.Selected - 1
	if b.Selected < 0 {
		start = len(b.Selectable) - 1
	}
	if !b.seek(start, -1) && b.Wrap {
		b.seek(len(b.Selectable)-1, -1)
	}
}

// Home moves to the first selectable slot.
func (b *Bar) Home() { b.seek(0, 1) }

// End moves to the last selectable slot.
func (b *Bar) End() { b.seek(len(b.Selectable)-1, -1) }

// Left moves one column left on the same page, if there is one.
func (b *Bar) Left() {
	if b.Selected >= 0 && (b.Selected%b.PageSize())/b.height() > 0 {
		b.nearest(b.Selected - b.height())
	}
}

// Right moves one column right on the same page, or to the page's last slot
// when the next column is shorter.
func (b *Bar) Right() {
	if b.Selected < 0 || (b.Selected%b.PageSize())/b.height() >= b.columns()-1 {
		return
	}
	pageEnd := min(len(b.Selectable)-1, (b.Page()+1)*b.PageSize()-1)
	if b.Selected+b.height() > pageEnd && b.Selected/b.height() == pageEnd/b.height() {
		return
	}
	b.nearest(min(pageEnd, b.Selected+b.height()))
}

// PageDown moves a page forward, to the nearest selectable slot.
func (b *Bar) PageDown() { b.nearest(min(len(b.Selectable)-1, max(0, b.Selected)+b.PageSize())) }

// PageUp moves a page back. Landing on a heading continues to the choice
// after it.
func (b *Bar) PageUp() { b.nearest(max(0, b.Selected-b.PageSize())) }

// nearest moves to target or the first selectable slot after it, then before.
func (b *Bar) nearest(target int) {
	if target < 0 || target >= len(b.Selectable) {
		return
	}
	if !b.seek(target, 1) {
		b.seek(target, -1)
	}
}

// Select highlights slot if it is selectable and reports whether it did.
func (b *Bar) Select(slot int) bool {
	if slot < 0 || slot >= len(b.Selectable) || !b.Selectable[slot] {
		return false
	}
	b.Selected = slot
	return true
}

// Scroll returns the first slot to show in a window of capacity rows so that
// the bar stays visible, starting from the previous top.
func (b *Bar) Scroll(top, capacity int) int {
	capacity = max(1, capacity)
	if b.Selected >= 0 {
		top = min(top, b.Selected)
		top = max(top, b.Selected-capacity+1)
	}
	return max(0, min(top, len(b.Selectable)-capacity))
}

// Navigate applies a movement key: arrows, Tab and Shift-Tab, Home, End,
// Page Up and Page Down. Left and Right move between columns when there is
// more than one; otherwise they act as Up and Down when sideways is set. It
// reports whether k was a movement key.
func (b *Bar) Navigate(k input.Key, sideways bool) bool {
	switch k {
	case input.KeyUp, input.KeyBackTab:
		b.Previous()
	case input.KeyDown, input.KeyTab:
		b.Next()
	case input.KeyLeft, input.KeyRight:
		switch {
		case b.columns() > 1 && k == input.KeyLeft:
			b.Left()
		case b.columns() > 1:
			b.Right()
		case !sideways:
			return false
		case k == input.KeyLeft:
			b.Previous()
		default:
			b.Next()
		}
	case input.KeyHome:
		b.Home()
	case input.KeyEnd:
		b.End()
	case input.KeyPgUp:
		b.PageUp()
	case input.KeyPgDn:
		b.PageDown()
	default:
		return false
	}
	return true
}

// Geometry places a bar's current page on the screen in 1-based cells.
type Geometry struct {
	Column, Row int // Top-left cell of the first column.
	CellWidth   int // Width of one column's cells.
	Gap         int // Blank cells between columns.
}

// At returns the slot drawn at a 1-based cell on the bar's current page, or
// -1 when the cell is outside every slot or the slot cannot be selected.
// Pass the first slot shown when a single column scrolls instead of paging,
// or -1 to use the bar's page.
func (b *Bar) At(g Geometry, top, col, row int) int {
	if col < g.Column || row < g.Row || row >= g.Row+b.height() {
		return -1
	}
	stride := g.CellWidth + g.Gap
	column := (col - g.Column) / max(1, stride)
	if column >= b.columns() || (col-g.Column)%max(1, stride) >= g.CellWidth {
		return -1
	}
	if top < 0 {
		top = b.Page() * b.PageSize()
	}
	slot := top + column*b.height() + row - g.Row
	if slot >= len(b.Selectable) || !b.Selectable[slot] {
		return -1
	}
	return slot
}

// Match reports whether typed is one of codes and whether a longer code
// starts with it, for menus with multi-character commands. Matching ignores
// ASCII case.
func Match(typed string, codes []string) (exact, longer bool) {
	typed = strings.ToUpper(typed)
	for _, code := range codes {
		code = strings.ToUpper(code)
		if code == typed {
			exact = true
		} else if strings.HasPrefix(code, typed) {
			longer = true
		}
	}
	return
}

// Shortcut paints a three-cell "[K]" hotkey marker for a row drawn in
// rowStyle, at a color depth of 16 (or less), 256 or 1<<24 colors. A depth of
// zero draws it plain. It restores rowStyle afterwards.
func Shortcut(key byte, depth int, rowStyle string) string {
	if key < ' ' || key >= 127 {
		return "   "
	}
	bracket, letter := "\x1b[22;96m", "\x1b[1;93m"
	switch {
	case depth >= 1<<24:
		bracket, letter = "\x1b[22;38;2;156;224;252m", "\x1b[1;38;2;255;207;111m"
	case depth >= 256:
		bracket, letter = "\x1b[22;38;5;153m", "\x1b[1;38;5;222m"
	case depth == 0:
		return "[" + string(key) + "]"
	}
	return bracket + "[" + letter + string(key) + bracket + "]\x1b[0m" + rowStyle
}
