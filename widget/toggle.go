package widget

import (
	"image"
	"image/color"

	"github.com/pridkett/bbs-common/input"
)

// Toggle is an on/off switch with a label. Enter, Space, its hotkey or a
// click flips it and emits Change with "on" or "off".
type Toggle struct {
	Node
	On    bool
	Label string
	Text  Text
	// Track and Knob colour the procedural switch; Accent fills the track
	// when on and rings it when focused.
	Track, Knob, Accent color.NRGBA
	// OnSkin and OffSkin replace the procedural switch with art.
	OnSkin, OffSkin *Skin
	box             image.Rectangle
}

// NewToggle lays a switch at the left of box with its label beside it.
func NewToggle(id, label string, box image.Rectangle, on bool) *Toggle {
	return &Toggle{
		Node:   Node{ID: id, Shape: Rect(box), Focusable: true},
		On:     on,
		Label:  label,
		Track:  color.NRGBA{60, 52, 48, 255},
		Knob:   color.NRGBA{236, 226, 210, 255},
		Accent: color.NRGBA{196, 40, 32, 255},
		box:    box,
	}
}

// switchBox is the switch's rectangle within the toggle.
func (t *Toggle) switchBox() image.Rectangle {
	h := t.box.Dy()
	w := h * 9 / 5
	return image.Rect(t.box.Min.X, t.box.Min.Y, t.box.Min.X+w, t.box.Max.Y)
}

// Extent covers the focus ring.
func (t *Toggle) Extent() image.Rectangle { return t.box.Inset(-4) }

// Draw paints the switch and label.
func (t *Toggle) Draw(dst *image.NRGBA) {
	state := t.State()
	sw := t.switchBox()
	if skin := t.skin(); skin != nil {
		if art := skin.Art(state); art != nil {
			Over(dst, art)
		}
	} else {
		if state == Focus || state == Pressed {
			overMask(dst, RoundRect(sw.Inset(-3), sw.Dy()/2+3), color.NRGBA{t.Accent.R, t.Accent.G, t.Accent.B, 150})
		}
		track := t.Track
		if t.On {
			track = t.Accent
		}
		knob := t.Knob
		if state == Disabled {
			track, knob = dim(track), dim(knob)
		}
		overMask(dst, RoundRect(sw, sw.Dy()/2), track)
		d := sw.Dy() - 6
		x := sw.Min.X + 3
		if t.On {
			x = sw.Max.X - 3 - d
		}
		overMask(dst, Ellipse(image.Rect(x, sw.Min.Y+3, x+d, sw.Min.Y+3+d)), knob)
	}
	if t.Label != "" {
		text := t.Text
		if state == Disabled {
			text.Ink = color.NRGBA{128, 128, 128, 255}
		}
		m := text.face().Metrics()
		y := t.box.Min.Y + (t.box.Dy()+m.Ascent.Ceil()-m.Descent.Ceil())/2
		text.Draw(dst, t.Label, image.Pt(sw.Max.X+t.box.Dy()/2, y))
	}
}

func dim(c color.NRGBA) color.NRGBA {
	g := uint8((uint32(c.R) + uint32(c.G) + uint32(c.B)) / 6)
	return color.NRGBA{g, g, g, c.A}
}

func (t *Toggle) skin() *Skin {
	if t.On {
		return t.OnSkin
	}
	return t.OffSkin
}

// HandleKey flips on Enter or Space.
func (t *Toggle) HandleKey(k input.Key) bool {
	if k == input.KeyEnter || k == ' ' {
		t.Activate()
		return true
	}
	return false
}

// HandlePointer flips on press.
func (t *Toggle) HandlePointer(p Pointer) bool {
	if p.Kind == Press {
		t.Activate()
		return true
	}
	return false
}

// Activate flips the toggle.
func (t *Toggle) Activate() {
	if !t.usable() {
		return
	}
	t.SetOn(!t.On)
	t.Emit(Change, t.Value())
}

// SetOn sets the toggle without emitting an action.
func (t *Toggle) SetOn(on bool) {
	if t.On != on {
		t.On = on
		t.Invalidate()
	}
}

// Value is "on" or "off".
func (t *Toggle) Value() string {
	if t.On {
		return "on"
	}
	return "off"
}

// Describe names the toggle and its state.
func (t *Toggle) Describe() Entry {
	return Entry{ID: t.ID, Kind: "toggle", Label: t.Label, Hotkey: t.Hotkey, On: t.On, Disabled: t.disabled}
}
