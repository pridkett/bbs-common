package widget

import (
	"image"
	"image/color"

	"github.com/pridkett/bbs-common/input"
	"github.com/pridkett/bbs-common/wrap"
)

// ScrollPane shows word-wrapped text in a box that scrolls by wheel, by
// dragging its thumb or its text, and by Up, Down, PgUp, PgDn, Home and End
// while focused. Up at the top and Down at the bottom move focus on.
type ScrollPane struct {
	Node
	Text Text
	// Panel fills the box behind the text; Border outlines it when focused.
	Panel, Border, Thumb color.NRGBA
	Padding              int

	box      image.Rectangle
	text     string
	lines    []string
	offset   int // pixels scrolled
	dragFrom image.Point
	dragAt   int  // offset when the drag began
	thumbing bool // dragging the thumb rather than the text
}

const scrollBar = 8

// NewScrollPane makes a focusable pane.
func NewScrollPane(id string, box image.Rectangle, text string, style Text) *ScrollPane {
	p := &ScrollPane{
		Node:    Node{ID: id, Shape: Rect(box), Focusable: true},
		Text:    style,
		Panel:   color.NRGBA{12, 10, 10, 200},
		Border:  color.NRGBA{214, 170, 92, 255},
		Thumb:   color.NRGBA{214, 170, 92, 220},
		Padding: 10,
		box:     box,
	}
	p.SetText(text)
	return p
}

func (p *ScrollPane) inner() image.Rectangle { return p.box.Inset(p.Padding) }

func (p *ScrollPane) textBox() image.Rectangle {
	in := p.inner()
	in.Max.X -= scrollBar + 4
	return in
}

// SetText replaces and rewraps the text, keeping the scroll where it can.
func (p *ScrollPane) SetText(s string) {
	p.text = s
	p.lines = wrap.Measure(s, p.textBox().Dx(), p.Text.runeWidth)
	p.scrollTo(p.offset)
	p.Invalidate()
}

// Lines is the wrapped text.
func (p *ScrollPane) Lines() []string { return p.lines }

// Offset is how far the text is scrolled, in pixels.
func (p *ScrollPane) Offset() int { return p.offset }

func (p *ScrollPane) contentHeight() int { return len(p.lines) * p.Text.LineHeight() }

func (p *ScrollPane) maxOffset() int { return max(0, p.contentHeight()-p.textBox().Dy()) }

// scrollTo clamps and applies an offset, reporting whether it moved.
func (p *ScrollPane) scrollTo(offset int) bool {
	offset = max(0, min(offset, p.maxOffset()))
	if offset == p.offset {
		return false
	}
	p.offset = offset
	p.Invalidate()
	return true
}

// Draw paints the panel, the visible lines and the scroll bar.
func (p *ScrollPane) Draw(dst *image.NRGBA) {
	fillRect(dst, p.box, p.Panel)
	state := p.State()
	if state == Focus || state == Pressed {
		outline(dst, p.box, p.Border, 2)
	}
	tb := p.textBox()
	clip, ok := dst.SubImage(tb).(*image.NRGBA)
	if ok && !clip.Rect.Empty() {
		lh := p.Text.LineHeight()
		first := p.offset / lh
		for i := first; i < len(p.lines); i++ {
			top := tb.Min.Y + i*lh - p.offset
			if top >= tb.Max.Y {
				break
			}
			p.Text.Draw(clip, p.lines[i], image.Pt(tb.Min.X, top+p.Text.Ascent()))
		}
	}
	if thumb, ok := p.thumb(); ok {
		track := p.track()
		fillRect(dst, track, color.NRGBA{p.Thumb.R, p.Thumb.G, p.Thumb.B, 50})
		overMask(dst, RoundRect(thumb, scrollBar/2), p.Thumb)
	}
}

func (p *ScrollPane) track() image.Rectangle {
	in := p.inner()
	return image.Rect(in.Max.X-scrollBar, in.Min.Y, in.Max.X, in.Max.Y)
}

// thumb is the scroll bar's handle, if the text overflows.
func (p *ScrollPane) thumb() (image.Rectangle, bool) {
	total := p.contentHeight()
	view := p.textBox().Dy()
	if total <= view {
		return image.Rectangle{}, false
	}
	track := p.track()
	h := max(scrollBar*2, track.Dy()*view/total)
	y := track.Min.Y + (track.Dy()-h)*p.offset/max(1, p.maxOffset())
	return image.Rect(track.Min.X, y, track.Max.X, y+h), true
}

// HandleKey scrolls.
func (p *ScrollPane) HandleKey(k input.Key) bool {
	lh := p.Text.LineHeight()
	page := max(lh, p.textBox().Dy()-lh)
	switch k {
	case input.KeyUp:
		return p.scrollTo(p.offset - lh)
	case input.KeyDown:
		return p.scrollTo(p.offset + lh)
	case input.KeyPgUp:
		p.scrollTo(p.offset - page)
	case input.KeyPgDn:
		p.scrollTo(p.offset + page)
	case input.KeyHome:
		p.scrollTo(0)
	case input.KeyEnd:
		p.scrollTo(p.maxOffset())
	default:
		return false
	}
	return true
}

// HandlePointer scrolls by wheel and drag.
func (p *ScrollPane) HandlePointer(e Pointer) bool {
	switch e.Kind {
	case Wheel:
		p.scrollTo(p.offset + e.Wheel*3*p.Text.LineHeight())
		return true
	case Press:
		p.dragFrom, p.dragAt = e.At, p.offset
		thumb, ok := p.thumb()
		p.thumbing = ok && e.At.In(p.track())
		if p.thumbing && !e.At.In(thumb) {
			// A click on the track jumps the thumb's centre there.
			p.scrollTo((e.At.Y - p.track().Min.Y - thumb.Dy()/2) * p.maxOffset() / max(1, p.track().Dy()-thumb.Dy()))
			p.dragAt = p.offset
		}
		return true
	case Drag:
		dy := e.At.Y - p.dragFrom.Y
		if p.thumbing {
			thumb, _ := p.thumb()
			p.scrollTo(p.dragAt + dy*p.maxOffset()/max(1, p.track().Dy()-thumb.Dy()))
		} else {
			p.scrollTo(p.dragAt - dy)
		}
		return true
	}
	return false
}

// Describe gives the pane's text.
func (p *ScrollPane) Describe() Entry { return Entry{ID: p.ID, Kind: "text", Text: p.text} }

// outline strokes a rectangle's edge inside it.
func outline(dst *image.NRGBA, r image.Rectangle, c color.NRGBA, width int) {
	fillRect(dst, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+width), c)
	fillRect(dst, image.Rect(r.Min.X, r.Max.Y-width, r.Max.X, r.Max.Y), c)
	fillRect(dst, image.Rect(r.Min.X, r.Min.Y+width, r.Min.X+width, r.Max.Y-width), c)
	fillRect(dst, image.Rect(r.Max.X-width, r.Min.Y+width, r.Max.X, r.Max.Y-width), c)
}
