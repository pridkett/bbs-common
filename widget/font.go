package widget

import (
	"image"
	"image/color"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Font is a TrueType or OpenType font that a game supplies, with faces
// cached by pixel size. Faces are not safe for concurrent use; a screen
// draws on one goroutine.
type Font struct {
	font  *opentype.Font
	mu    sync.Mutex
	faces map[int]font.Face
}

// ParseFont reads TTF or OTF data.
func ParseFont(data []byte) (*Font, error) {
	f, err := opentype.Parse(data)
	if err != nil {
		return nil, err
	}
	return &Font{font: f, faces: map[int]font.Face{}}, nil
}

var defaultFont = sync.OnceValue(func() *Font {
	f, err := ParseFont(goregular.TTF)
	if err != nil {
		panic(err)
	}
	return f
})

// DefaultFont is Go Regular, for widgets given no font.
func DefaultFont() *Font { return defaultFont() }

// Face is the font at a size in pixels.
func (f *Font) Face(px int) font.Face {
	if f == nil {
		f = DefaultFont()
	}
	px = max(1, px)
	f.mu.Lock()
	defer f.mu.Unlock()
	if face, ok := f.faces[px]; ok {
		return face
	}
	face, err := opentype.NewFace(f.font, &opentype.FaceOptions{Size: float64(px), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err) // only for invalid sizes, which max rules out
	}
	f.faces[px] = face
	return face
}

// Text is a font, size and colour.
type Text struct {
	Font *Font // nil means DefaultFont
	Size int   // pixels; zero means 16
	Ink  color.Color
}

func (t Text) face() font.Face {
	size := t.Size
	if size == 0 {
		size = 16
	}
	return t.Font.Face(size)
}

func (t Text) ink() color.Color {
	if t.Ink == nil {
		return color.White
	}
	return t.Ink
}

// Width is the advance of s in pixels.
func (t Text) Width(s string) int { return font.MeasureString(t.face(), s).Ceil() }

// LineHeight is the distance between baselines.
func (t Text) LineHeight() int { return t.face().Metrics().Height.Ceil() }

// runeWidth is one rune's advance, for wrapping.
func (t Text) runeWidth(r rune) int {
	adv, ok := t.face().GlyphAdvance(r)
	if !ok {
		return 0
	}
	return adv.Round()
}

// Draw writes s with its baseline starting at dot.
func (t Text) Draw(dst *image.NRGBA, s string, dot image.Point) {
	d := font.Drawer{Dst: dst, Src: image.NewUniform(t.ink()), Face: t.face(), Dot: fixed.P(dot.X, dot.Y)}
	d.DrawString(s)
}

// DrawCentered writes s centred in box, horizontally and on the font's
// ascent and descent.
func (t Text) DrawCentered(dst *image.NRGBA, s string, box image.Rectangle) {
	m := t.face().Metrics()
	w := t.Width(s)
	x := box.Min.X + (box.Dx()-w)/2
	y := box.Min.Y + (box.Dy()+m.Ascent.Ceil()-m.Descent.Ceil())/2
	t.Draw(dst, s, image.Pt(x, y))
}

// Ascent is the height above the baseline.
func (t Text) Ascent() int { return t.face().Metrics().Ascent.Ceil() }
