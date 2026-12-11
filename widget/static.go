package widget

import (
	"image"
	"image/color"

	"github.com/pridkett/bbs-common/wrap"
)

// Label is static text, word-wrapped to its box. It takes no focus.
type Label struct {
	Node
	Text   Text
	Center bool
	text   string
	lines  []string
}

// NewLabel places text in box.
func NewLabel(id string, box image.Rectangle, text string, style Text) *Label {
	l := &Label{Node: Node{ID: id, Shape: Rect(box)}, Text: style}
	l.SetText(text)
	return l
}

// SetText replaces the text.
func (l *Label) SetText(s string) {
	l.text = s
	l.lines = wrap.Measure(s, l.Shape.Bounds().Dx(), l.Text.runeWidth)
	l.Invalidate()
}

// Draw paints the lines from the top of the box.
func (l *Label) Draw(dst *image.NRGBA) {
	drawLines(dst, l.Shape.Bounds(), l.lines, l.Text, l.Center)
}

func drawLines(dst *image.NRGBA, box image.Rectangle, lines []string, t Text, center bool) {
	lh, ascent := t.LineHeight(), t.Ascent()
	for i, line := range lines {
		y := box.Min.Y + i*lh
		if y >= box.Max.Y {
			break
		}
		x := box.Min.X
		if center {
			x += (box.Dx() - t.Width(line)) / 2
		}
		t.Draw(dst, line, image.Pt(x, y+ascent))
	}
}

// Describe gives the label's text.
func (l *Label) Describe() Entry { return Entry{ID: l.ID, Kind: "label", Text: l.text} }

// Picture is static art in canvas pixels. It takes no focus.
type Picture struct {
	Node
	Art image.Image
}

// NewPicture shows art where its bounds say (see Place).
func NewPicture(id string, art image.Image) *Picture {
	return &Picture{Node: Node{ID: id, Shape: Rect(art.Bounds())}, Art: art}
}

// Draw paints the art.
func (p *Picture) Draw(dst *image.NRGBA) { Over(dst, p.Art) }

// Dialog is a modal panel with a title, body text and its own widgets.
// Screen.Open shows it over a shaded backdrop; Escape emits Cancel with the
// dialog's ID. Activating one of its buttons emits that button's action;
// the game closes the dialog with Screen.Close.
type Dialog struct {
	Node
	Title, Body string
	TitleText   Text
	BodyText    Text
	// Panel is art for the whole box, such as a nine-slice; nil draws a
	// plain panel in Fill with an Edge.
	Panel      image.Image
	Fill, Edge color.NRGBA
	Padding    int

	children []Widget
	lines    []string
	mask     *image.Alpha
}

// NewDialog makes a dialog filling box.
func NewDialog(id string, box image.Rectangle, title, body string) *Dialog {
	d := &Dialog{
		Node:      Node{ID: id, Shape: Rect(box)},
		Title:     title,
		Body:      body,
		TitleText: Text{Size: 24, Ink: color.NRGBA{240, 200, 120, 255}},
		BodyText:  Text{Size: 16, Ink: color.NRGBA{230, 222, 210, 255}},
		Fill:      color.NRGBA{28, 20, 18, 245},
		Edge:      color.NRGBA{160, 40, 30, 255},
		Padding:   18,
	}
	return d
}

// Add puts widgets inside the dialog. Add them before Open.
func (d *Dialog) Add(ws ...Widget) { d.children = append(d.children, ws...) }

// Widgets is the dialog's content.
func (d *Dialog) Widgets() []Widget { return d.children }

// BodyBox is where the body text goes: below the title.
func (d *Dialog) BodyBox() image.Rectangle {
	in := d.Shape.Bounds().Inset(d.Padding)
	if d.Title != "" {
		in.Min.Y += d.TitleText.LineHeight() + d.Padding/2
	}
	return in
}

// Extent covers the panel's shadow.
func (d *Dialog) Extent() image.Rectangle { return d.Shape.Bounds().Inset(-8) }

// Draw paints the panel, title and body.
func (d *Dialog) Draw(dst *image.NRGBA) {
	box := d.Shape.Bounds()
	if d.Panel != nil {
		Over(dst, d.Panel)
	} else {
		if d.mask == nil {
			d.mask = RoundRect(box, 10)
		}
		shadow := RoundRect(box.Add(image.Pt(4, 6)).Inset(-2), 12)
		overMask(dst, shadow, color.NRGBA{A: 120})
		overMask(dst, d.mask, d.Fill)
		overMask(dst, subtract(d.mask, RoundRect(box.Inset(3), 8)), d.Edge)
	}
	if d.Title != "" {
		in := box.Inset(d.Padding)
		d.TitleText.Draw(dst, d.Title, image.Pt(in.Min.X, in.Min.Y+d.TitleText.Ascent()))
	}
	if d.Body != "" {
		bb := d.BodyBox()
		if d.lines == nil {
			d.lines = wrap.Measure(d.Body, bb.Dx(), d.BodyText.runeWidth)
		}
		drawLines(dst, bb, d.lines, d.BodyText, false)
	}
}

// Describe gives the dialog's title and body.
func (d *Dialog) Describe() Entry {
	return Entry{ID: d.ID, Kind: "dialog", Label: d.Title, Text: d.Body}
}

// Form lays labelled fields in rows inside a box and collects their values.
// Add its widgets to a screen or a dialog.
type Form struct {
	Box        image.Rectangle
	LabelWidth int // pixels for the label column; zero for a third of the box
	Row, Gap   int // row height and space between rows; zero for 40 and 12
	Text       Text
	widgets    []Widget
	fields     []Widget
	next       int
}

// NewForm starts an empty form.
func NewForm(box image.Rectangle, style Text) *Form { return &Form{Box: box, Text: style} }

func (f *Form) row() (label, field image.Rectangle) {
	h, g := f.Row, f.Gap
	if h == 0 {
		h = 40
	}
	if g == 0 {
		g = 12
	}
	lw := f.LabelWidth
	if lw == 0 {
		lw = f.Box.Dx() / 3
	}
	y := f.Box.Min.Y + f.next*(h+g)
	f.next++
	label = image.Rect(f.Box.Min.X, y+(h-f.Text.LineHeight())/2, f.Box.Min.X+lw-8, y+h)
	field = image.Rect(f.Box.Min.X+lw, y, f.Box.Max.X, y+h)
	return label, field
}

// Field adds a labelled text field.
func (f *Form) Field(id, label string) *TextField {
	lb, fb := f.row()
	field := NewTextField(id, fb, f.Text)
	field.Order = len(f.fields)
	f.widgets = append(f.widgets, NewLabel(id+".label", lb, label, f.Text), field)
	f.fields = append(f.fields, field)
	return field
}

// Toggle adds a labelled toggle.
func (f *Form) Toggle(id, label string, on bool) *Toggle {
	lb, fb := f.row()
	fb.Max.Y = fb.Min.Y + fb.Dy()*3/4
	fb = fb.Add(image.Pt(0, fb.Dy()/6))
	t := NewToggle(id, "", fb, on)
	t.Order = len(f.fields)
	f.widgets = append(f.widgets, NewLabel(id+".label", lb, label, f.Text), t)
	f.fields = append(f.fields, t)
	return t
}

// Widgets is everything the form made, labels included.
func (f *Form) Widgets() []Widget { return f.widgets }

// Values maps field IDs to text, and toggle IDs to "on" or "off".
func (f *Form) Values() map[string]string {
	out := map[string]string{}
	for _, w := range f.fields {
		switch w := w.(type) {
		case *TextField:
			out[w.ID] = w.Value()
		case *Toggle:
			out[w.ID] = w.Value()
		}
	}
	return out
}
