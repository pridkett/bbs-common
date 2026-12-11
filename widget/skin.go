package widget

import (
	"image"
	"image/color"
)

// State is how a widget looks.
type State uint8

const (
	Idle State = iota
	Focus
	Pressed
	Disabled
	stateCount
)

func (s State) String() string {
	return [...]string{"idle", "focus", "pressed", "disabled"}[s]
}

// Skin is a widget's art per state, each image placed in canvas pixels
// (see Place). Missing states fall back: Pressed to Focus, Focus to Idle,
// and Disabled to a dimmed, desaturated Idle made on first use.
type Skin struct {
	Idle, Focus, Pressed, Disabled image.Image
	dimmed                         image.Image
}

// Art is the image for a state, or nil for a skin with no art.
func (s *Skin) Art(state State) image.Image {
	switch state {
	case Pressed:
		if s.Pressed != nil {
			return s.Pressed
		}
		return s.Art(Focus)
	case Focus:
		if s.Focus != nil {
			return s.Focus
		}
	case Disabled:
		if s.Disabled != nil {
			return s.Disabled
		}
		if s.dimmed == nil && s.Idle != nil {
			s.dimmed = Tint(s.Idle, 0, 0.15, 0.55)
		}
		return s.dimmed
	}
	return s.Idle
}

// Bounds covers the art of every state, which may reach past the shape,
// such as a glow.
func (s *Skin) Bounds() image.Rectangle {
	var r image.Rectangle
	for _, art := range []image.Image{s.Idle, s.Focus, s.Pressed, s.Disabled} {
		if art != nil {
			r = r.Union(art.Bounds())
		}
	}
	return r
}

// Treatment derives focus and pressed art from idle art.
type Treatment struct {
	Rim                color.NRGBA // edge light; zero for none
	Inner, Outer       int         // rim depth inside and halo width outside, in pixels
	Hue                float64     // degrees added on focus
	Saturation, Light  float64     // factors on focus; zero means 1
	PressedLight       float64     // lightness factor when pressed; zero means 0.8
	PressedOffset      image.Point // nudge when pressed, such as (1, 2)
	DisabledSaturation float64     // zero means 0.15
	DisabledLightness  float64     // zero means 0.55
}

// Treat builds a skin from idle art and the shape's mask: focus art is the
// idle art shifted in colour with its rim lit, and pressed art is focus art
// darkened and nudged. This is the blood splotch whose rim lights up and
// whose colour turns fresher when focused.
func Treat(idle image.Image, mask *image.Alpha, t Treatment) Skin {
	one := func(v, fallback float64) float64 {
		if v == 0 {
			return fallback
		}
		return v
	}
	focusBase := Tint(idle, t.Hue, one(t.Saturation, 1), one(t.Light, 1))
	var glow *image.NRGBA
	if t.Rim.A != 0 {
		glow = RimGlow(mask, t.Rim, t.Inner, t.Outer)
	}
	compose := func(base *image.NRGBA, light float64, offset image.Point) *image.NRGBA {
		art := base
		if light != 1 {
			art = Tint(base, 0, 1, light)
		}
		box := art.Rect.Add(offset)
		if glow != nil {
			box = box.Union(glow.Rect.Add(offset))
		}
		out := image.NewNRGBA(box)
		if glow != nil {
			Over(out, Place(glow, glow.Rect.Min.Add(offset)))
		}
		Over(out, Place(art, art.Rect.Min.Add(offset)))
		if glow != nil {
			// The rim lies on top of the art's edge; the halo sits beneath.
			rim := RimGlow(mask, t.Rim, t.Inner, 0)
			Over(out, Place(rim, rim.Rect.Min.Add(offset)))
		}
		return out
	}
	return Skin{
		Idle:     idle,
		Focus:    compose(focusBase, 1, image.Point{}),
		Pressed:  compose(focusBase, one(t.PressedLight, 0.8), t.PressedOffset),
		Disabled: Tint(idle, 0, one(t.DisabledSaturation, 0.15), one(t.DisabledLightness, 0.55)),
	}
}

// SheetSkin cuts a skin from a sprite sheet: tiles of size tile, in a row,
// in the order idle, focus, pressed, disabled. Tiles past the sheet's edge
// are left to fall back. Each tile is placed at origin.
func SheetSkin(sheet image.Image, tile image.Point, row int, origin image.Point) Skin {
	b := sheet.Bounds()
	cut := func(col int) image.Image {
		r := image.Rectangle{Min: b.Min.Add(image.Pt(col*tile.X, row*tile.Y))}
		r.Max = r.Min.Add(tile)
		if !r.In(b) {
			return nil
		}
		sub := image.NewNRGBA(r)
		src := toNRGBA(sheet)
		Over(sub, src.SubImage(r))
		return Place(sub, origin)
	}
	return Skin{Idle: cut(0), Focus: cut(1), Pressed: cut(2), Disabled: cut(3)}
}

// PlainSkin paints a shape in solid colours: fill when idle, a lighter fill
// with a lit rim when focused.
func PlainSkin(shape Shape, fill, rim color.NRGBA) Skin {
	idle := FillMask(shape.Mask(), fill)
	return Treat(idle, shape.Mask(), Treatment{Rim: rim, Inner: 3, Outer: 6, Light: 1.25, PressedOffset: image.Pt(0, 1)})
}
