package widget

import (
	"image"
	"image/color"
	"time"

	"github.com/pridkett/bbs-common/input"
)

// Button is a shaped, skinned control. Enter, Space, its hotkey or a click
// emits Activate.
type Button struct {
	Node
	Skin  Skin
	Label string
	Text  Text
	// FocusInk colours the label when focused; nil keeps Text.Ink.
	FocusInk color.Color
	// LabelBox is where the label is centred; empty means the shape's bounds.
	LabelBox image.Rectangle
	// Frames loop over the button while it has focus, such as Sweep or
	// Drip, in terminals that play animations.
	Frames []image.Image
	Gap    time.Duration
}

// NewButton makes a focusable button with a shape and its art.
func NewButton(id string, shape Shape, skin Skin) *Button {
	return &Button{Node: Node{ID: id, Shape: shape, Focusable: true}, Skin: skin, Gap: 90 * time.Millisecond}
}

// Draw paints the art for the current state and the label.
func (b *Button) Draw(dst *image.NRGBA) {
	state := b.State()
	if art := b.Skin.Art(state); art != nil {
		Over(dst, art)
	}
	if b.Label == "" {
		return
	}
	box := b.LabelBox
	if box.Empty() {
		box = b.Shape.Bounds()
	}
	t := b.Text
	switch state {
	case Focus, Pressed:
		if b.FocusInk != nil {
			t.Ink = b.FocusInk
		}
		if state == Pressed && b.Skin.Pressed != nil && b.Skin.Focus != nil {
			// Follow the pressed art's nudge.
			box = box.Add(b.Skin.Pressed.Bounds().Min.Sub(b.Skin.Focus.Bounds().Min))
		}
	case Disabled:
		t.Ink = color.NRGBA{128, 128, 128, 255}
	}
	t.DrawCentered(dst, b.Label, box)
}

// Extent covers the skin's glow.
func (b *Button) Extent() image.Rectangle { return b.Skin.Bounds() }

// HandleKey activates on Enter or Space.
func (b *Button) HandleKey(k input.Key) bool {
	if k == input.KeyEnter || k == ' ' {
		b.Activate()
		return true
	}
	return false
}

// HandlePointer activates on press: terminals without drag tracking never
// report a release.
func (b *Button) HandlePointer(p Pointer) bool {
	if p.Kind == Press {
		b.Activate()
		return true
	}
	return false
}

// Activate emits the button's action.
func (b *Button) Activate() {
	if b.usable() {
		b.Emit(Activate, "")
	}
}

// Animation is the focus loop.
func (b *Button) Animation(func(image.Rectangle) *image.NRGBA) ([]image.Image, time.Duration) {
	if len(b.Frames) < 2 || b.State() != Focus {
		return nil, 0
	}
	return b.Frames, b.Gap
}

// Describe names the button.
func (b *Button) Describe() Entry {
	return Entry{ID: b.ID, Kind: "button", Label: b.Label, Hotkey: b.Hotkey, Disabled: b.disabled}
}
