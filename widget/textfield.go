package widget

import (
	"image"
	"image/color"
	"image/draw"
	"strings"
	"time"
	"unicode"

	"github.com/pridkett/bbs-common/input"
)

// TextField is a single line of editable text with a pixel caret. Printable
// keys insert; Backspace, Delete, Left, Right, Home and End edit; a click
// places the caret; Enter emits Submit with the text.
type TextField struct {
	Node
	Text          Text
	Placeholder   string
	Max           int  // runes; zero for no limit
	Mask          rune // shown instead of each rune, such as '*'
	Panel, Border color.NRGBA
	Caret, Hint   color.NRGBA
	Padding       int
	// BlinkGap is the caret's blink in terminals that play animations;
	// zero for a steady caret.
	BlinkGap time.Duration

	box           image.Rectangle
	value         []rune
	caret, scroll int
	hideCaret     bool
	panel, ring   *image.Alpha
}

// NewTextField makes a focusable field.
func NewTextField(id string, box image.Rectangle, style Text) *TextField {
	return &TextField{
		Node:     Node{ID: id, Shape: Rect(box), Focusable: true},
		Text:     style,
		Panel:    color.NRGBA{16, 12, 12, 230},
		Border:   color.NRGBA{120, 100, 80, 255},
		Caret:    color.NRGBA{255, 226, 160, 255},
		Hint:     color.NRGBA{120, 110, 100, 255},
		Padding:  8,
		box:      box,
		BlinkGap: 530 * time.Millisecond,
	}
}

// Value is the field's text.
func (f *TextField) Value() string { return string(f.value) }

// SetValue replaces the text and puts the caret at its end.
func (f *TextField) SetValue(s string) {
	f.value = []rune(s)
	if f.Max > 0 && len(f.value) > f.Max {
		f.value = f.value[:f.Max]
	}
	f.caret = len(f.value)
	f.follow()
	f.Invalidate()
}

// CaretIndex is the caret's position in runes.
func (f *TextField) CaretIndex() int { return f.caret }

func (f *TextField) inner() image.Rectangle { return f.box.Inset(f.Padding) }

func (f *TextField) shown(to int) string {
	if f.Mask != 0 {
		return strings.Repeat(string(f.Mask), to)
	}
	return string(f.value[:to])
}

// caretX is the caret's x offset from the start of the text.
func (f *TextField) caretX(i int) int { return f.Text.Width(f.shown(i)) }

// follow scrolls so the caret stays inside the field.
func (f *TextField) follow() {
	x := f.caretX(f.caret)
	w := f.inner().Dx() - 2
	switch {
	case x-f.scroll > w:
		f.scroll = x - w
	case x < f.scroll:
		f.scroll = x
	}
	f.scroll = max(0, f.scroll)
}

func (f *TextField) caretRect() image.Rectangle {
	in := f.inner()
	x := in.Min.X + f.caretX(f.caret) - f.scroll
	return image.Rect(x, in.Min.Y, x+2, in.Max.Y)
}

// Draw paints the box, the text or placeholder and, when focused, the caret.
func (f *TextField) Draw(dst *image.NRGBA) {
	state := f.State()
	if f.panel == nil {
		f.panel = RoundRect(f.box, 6)
		f.ring = subtract(f.panel, RoundRect(f.box.Inset(2), 4))
	}
	overMask(dst, f.panel, f.Panel)
	border := f.Border
	if state == Focus || state == Pressed {
		border = f.Caret
	}
	overMask(dst, f.ring, border)
	in := f.inner()
	clip, _ := dst.SubImage(in).(*image.NRGBA)
	m := f.Text.face().Metrics()
	base := in.Min.Y + (in.Dy()+m.Ascent.Ceil()-m.Descent.Ceil())/2
	if len(f.value) == 0 && f.Placeholder != "" && state != Focus {
		hint := f.Text
		hint.Ink = f.Hint
		hint.Draw(clip, f.Placeholder, image.Pt(in.Min.X, base))
	} else {
		text := f.Text
		if state == Disabled {
			text.Ink = f.Hint
		}
		text.Draw(clip, f.shown(len(f.value)), image.Pt(in.Min.X-f.scroll, base))
	}
	if f.Focused() && !f.disabled && !f.hideCaret {
		fillRect(dst, f.caretRect().Intersect(in), f.Caret)
	}
}

// subtract removes b's coverage from a.
func subtract(a, b *image.Alpha) *image.Alpha {
	out := image.NewAlpha(a.Rect)
	draw.Draw(out, a.Rect, a, a.Rect.Min, draw.Src)
	r := a.Rect.Intersect(b.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			i := out.PixOffset(x, y)
			out.Pix[i] = uint8(uint32(out.Pix[i]) * (255 - uint32(b.Pix[b.PixOffset(x, y)])) / 255)
		}
	}
	return out
}

// HandleKey edits the text.
func (f *TextField) HandleKey(k input.Key) bool {
	switch k {
	case input.KeyBackspace, 127:
		if f.caret > 0 {
			f.value = append(f.value[:f.caret-1], f.value[f.caret:]...)
			f.caret--
		}
	case input.KeyDelete:
		if f.caret < len(f.value) {
			f.value = append(f.value[:f.caret], f.value[f.caret+1:]...)
		}
	case input.KeyLeft:
		f.caret = max(0, f.caret-1)
	case input.KeyRight:
		f.caret = min(len(f.value), f.caret+1)
	case input.KeyHome:
		f.caret = 0
	case input.KeyEnd:
		f.caret = len(f.value)
	case input.KeyEnter:
		f.Emit(Submit, f.Value())
		return true
	default:
		if !k.IsRune() || !unicode.IsPrint(k.Rune()) {
			return false
		}
		if f.Max > 0 && len(f.value) >= f.Max {
			return true
		}
		f.value = append(f.value[:f.caret], append([]rune{k.Rune()}, f.value[f.caret:]...)...)
		f.caret++
	}
	f.follow()
	f.Invalidate()
	return true
}

// HandlePointer puts the caret at the nearest gap between runes.
func (f *TextField) HandlePointer(p Pointer) bool {
	if p.Kind != Press && p.Kind != Drag {
		return false
	}
	x := p.At.X - f.inner().Min.X + f.scroll
	best, bestD := 0, -1
	for i := 0; i <= len(f.value); i++ {
		d := f.caretX(i) - x
		if d < 0 {
			d = -d
		}
		if bestD < 0 || d < bestD {
			best, bestD = i, d
		}
	}
	if best != f.caret {
		f.caret = best
		f.follow()
		f.Invalidate()
	}
	return true
}

// Activate submits the field.
func (f *TextField) Activate() { f.Emit(Submit, f.Value()) }

// Animation blinks the caret: frames of the field with and without it.
func (f *TextField) Animation(snap func(image.Rectangle) *image.NRGBA) ([]image.Image, time.Duration) {
	if !f.Focused() || f.disabled || f.BlinkGap <= 0 {
		return nil, 0
	}
	r := f.caretRect().Intersect(f.inner())
	if r.Empty() {
		return nil, 0
	}
	on := snap(r)
	f.hideCaret = true
	off := snap(r)
	f.hideCaret = false
	return []image.Image{on, off}, f.BlinkGap
}

// Describe gives the field's label and value.
func (f *TextField) Describe() Entry {
	return Entry{ID: f.ID, Kind: "field", Label: f.Placeholder, Text: f.Value(), Hotkey: f.Hotkey, Disabled: f.disabled}
}
