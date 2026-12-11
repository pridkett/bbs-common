package widget

import (
	"bytes"
	"image"
	"image/color"
	"slices"
	"strings"
	"testing"

	"github.com/pridkett/bbs-common/input"
)

func blank(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	return img
}

// A triangle answers only inside its outline, not in its bounding box.
func TestShapesHitPixelExactly(t *testing.T) {
	tri := Polygon(image.Pt(10, 10), image.Pt(110, 10), image.Pt(10, 110))
	if !tri.Contains(image.Pt(20, 20)) || tri.Contains(image.Pt(100, 100)) || tri.Contains(image.Pt(5, 5)) {
		t.Fatal("polygon hit test is not exact")
	}
	art := image.NewNRGBA(image.Rect(0, 0, 4, 1))
	art.Pix[3], art.Pix[7] = 255, 40 // opaque, faint, clear, clear
	m := MaskShape(art, image.Pt(50, 60), 0)
	if !m.Contains(image.Pt(50, 60)) || m.Contains(image.Pt(51, 60)) || m.Contains(image.Pt(52, 60)) {
		t.Fatal("alpha mask hit test is not exact")
	}
	if m.Bounds() != image.Rect(50, 60, 52, 61) {
		t.Fatalf("mask bounds = %v, want them trimmed to covered pixels", m.Bounds())
	}
}

func grid(t *testing.T) (*Screen, []*Button) {
	t.Helper()
	s := NewScreen(blank(300, 200))
	var bs []*Button
	for i, r := range []image.Rectangle{
		image.Rect(10, 10, 60, 40), image.Rect(110, 10, 160, 40), // top row
		image.Rect(10, 110, 60, 140), image.Rect(200, 120, 250, 150), // bottom row
	} {
		shape := Rect(r)
		b := NewButton(string(rune('a'+i)), shape, PlainSkin(shape, color.NRGBA{100, 0, 0, 255}, color.NRGBA{255, 0, 0, 255}))
		b.Hotkey = rune('A' + i)
		bs = append(bs, b)
		s.Add(b)
	}
	s.Paint()
	return s, bs
}

func TestFocusMovesSpatiallyByTabAndByHotkey(t *testing.T) {
	s, bs := grid(t)
	s.Key(input.KeyTab)
	if s.Focused() != bs[0] {
		t.Fatal("Tab did not focus the first widget")
	}
	for _, step := range []struct {
		key  input.Key
		want int
	}{{input.KeyRight, 1}, {input.KeyDown, 3}, {input.KeyLeft, 2}, {input.KeyUp, 0}, {input.KeyBackTab, 3}} {
		s.Key(step.key)
		if s.Focused() != bs[step.want] {
			t.Fatalf("after %v focus is %s, want %s", step.key, s.Focused().Base().ID, bs[step.want].ID)
		}
	}
	bs[0].Neighbors[Down] = "d"
	s.Focus(bs[0])
	s.Key(input.KeyDown)
	if s.Focused() != bs[3] {
		t.Fatal("Neighbors did not override the spatial search")
	}
	r := s.Key('b')
	if s.Focused() != bs[1] || len(r.Actions) != 1 || r.Actions[0].Kind != Activate || r.Actions[0].ID != "b" {
		t.Fatalf("hotkey gave %+v", r.Actions)
	}
	bs[2].SetDisabled(true)
	if r := s.Key('c'); len(r.Actions) != 0 {
		t.Fatal("a disabled widget answered its hotkey")
	}
}

// Moving focus repaints only the two buttons involved, glow included.
func TestFocusDamagesOnlyTheWidgetsInvolved(t *testing.T) {
	s, bs := grid(t)
	s.Focus(bs[0])
	s.Paint()
	r := s.Key(input.KeyRight)
	var area int
	for _, d := range r.Damage {
		area += d.Dx() * d.Dy()
		if !d.In(extent(bs[0])) && !d.In(extent(bs[1])) {
			t.Fatalf("damage %v reaches past the focus change", d)
		}
	}
	if len(r.Damage) == 0 || area >= 300*200/4 {
		t.Fatalf("damage %v", r.Damage)
	}
	if !extent(bs[0]).In(bs[0].Shape.Bounds().Inset(-8)) || extent(bs[0]) == bs[0].Shape.Bounds() {
		t.Fatal("the extent does not cover the glow")
	}
}

// Painting only damaged rectangles gives the same raster as painting all.
func TestIncrementalPaintMatchesAFullPaint(t *testing.T) {
	s, bs := grid(t)
	pane := NewScrollPane("pane", image.Rect(150, 60, 290, 110), strings.Repeat("word ", 80), Text{Size: 12})
	field := NewTextField("field", image.Rect(10, 160, 150, 190), Text{Size: 12})
	s.Add(pane, field)
	s.Paint()
	s.Focus(bs[1])
	s.Pointer(Pointer{Kind: Wheel, At: image.Pt(200, 80), Wheel: 1})
	s.Focus(field)
	for _, r := range "hello" {
		s.Key(input.Key(r))
	}
	d := NewDialog("d", image.Rect(40, 40, 260, 160), "Title", "Body text")
	s.Open(d)
	s.Paint()
	s.Close()
	got, _ := s.Paint()
	want := s.Snapshot(s.Bounds())
	if !bytes.Equal(got.Pix, want.Pix) {
		t.Fatal("incremental painting drifted from a full repaint")
	}
}

func TestPointerPressActivatesTheShapeUnderIt(t *testing.T) {
	s, bs := grid(t)
	if r := s.Pointer(Pointer{Kind: Move, At: image.Pt(120, 20)}); s.Focused() != bs[1] || len(r.Actions) != 0 {
		t.Fatal("hover did not focus without activating")
	}
	r := s.Pointer(Pointer{Kind: Press, At: image.Pt(20, 20)})
	if len(r.Actions) != 1 || r.Actions[0].ID != "a" || bs[0].State() != Pressed {
		t.Fatalf("press gave %+v in state %v", r.Actions, bs[0].State())
	}
	s.Pointer(Pointer{Kind: Release, At: image.Pt(20, 20)})
	if bs[0].State() != Focus {
		t.Fatal("release left the button pressed")
	}
	if r := s.Pointer(Pointer{Kind: Press, At: image.Pt(90, 90)}); r.Handled {
		t.Fatal("a press on the background was handled")
	}
}

func TestDialogConfinesInputAndRestoresFocus(t *testing.T) {
	s, bs := grid(t)
	s.Focus(bs[3])
	d := NewDialog("ask", image.Rect(50, 50, 250, 150), "Sure?", "")
	yes := NewButton("yes", Rect(image.Rect(60, 110, 120, 140)), Skin{})
	no := NewButton("no", Rect(image.Rect(180, 110, 240, 140)), Skin{})
	d.Add(yes, no)
	s.Open(d)
	if s.Focused() != yes {
		t.Fatal("the dialog did not take focus")
	}
	if r := s.Pointer(Pointer{Kind: Press, At: image.Pt(20, 20)}); len(r.Actions) != 0 {
		t.Fatal("a widget beneath the dialog answered")
	}
	if s.Key('a'); s.Focused() != yes {
		t.Fatal("a hotkey beneath the dialog moved focus")
	}
	s.Key(input.KeyRight)
	if r := s.Key(input.KeyEnter); len(r.Actions) != 1 || r.Actions[0].ID != "no" {
		t.Fatalf("Enter gave %+v", r.Actions)
	}
	if r := s.Key(input.KeyEsc); len(r.Actions) != 1 || r.Actions[0].Kind != Cancel || r.Actions[0].ID != "ask" {
		t.Fatalf("Escape gave %+v", r.Actions)
	}
	s.Close()
	if s.Focused() != bs[3] || s.Dialog() != nil {
		t.Fatal("closing did not restore focus")
	}
}

func TestToggleTextFieldAndScrollPane(t *testing.T) {
	s := NewScreen(blank(400, 300))
	tog := NewToggle("t", "Gore", image.Rect(10, 10, 150, 34), false)
	field := NewTextField("f", image.Rect(10, 50, 200, 80), Text{Size: 14})
	field.Max = 6
	pane := NewScrollPane("p", image.Rect(220, 10, 390, 120), strings.Repeat("lorem ipsum ", 60), Text{Size: 14})
	s.Add(tog, field, pane)

	s.Focus(tog)
	if r := s.Key(' '); !tog.On || len(r.Actions) != 1 || r.Actions[0].Value != "on" {
		t.Fatal("Space did not turn the toggle on")
	}

	s.Focus(field)
	for _, r := range "abcdefgh" {
		s.Key(input.Key(r))
	}
	s.Key(input.KeyHome)
	s.Key(input.KeyDelete)
	s.Key(input.KeyEnd)
	s.Key(input.KeyBackspace)
	s.Key('Z')
	if field.Value() != "bcdeZ" {
		t.Fatalf("field = %q", field.Value())
	}
	if r := s.Key(input.KeyEnter); len(r.Actions) != 1 || r.Actions[0].Kind != Submit || r.Actions[0].Value != "bcdeZ" {
		t.Fatal("Enter did not submit")
	}
	if r := s.Key('t'); s.Focused() != field || len(r.Actions) != 0 {
		t.Fatal("typing in a field triggered a hotkey")
	}
	s.Pointer(Pointer{Kind: Press, At: image.Pt(18, 65)})
	if field.CaretIndex() != 0 {
		t.Fatalf("click put the caret at %d", field.CaretIndex())
	}
	frames, gap := s.Animation()
	if len(frames) != 2 || gap == 0 || bytes.Equal(frames[0].(*image.NRGBA).Pix, frames[1].(*image.NRGBA).Pix) {
		t.Fatal("the caret does not blink")
	}

	s.Focus(pane)
	if s.Key(input.KeyUp); s.Focused() != tog {
		t.Fatal("Up at the top of the pane did not move focus to the toggle beside it")
	}
	s.Focus(pane)
	s.Key(input.KeyDown)
	if pane.Offset() == 0 {
		t.Fatal("Down did not scroll")
	}
	s.Key(input.KeyEnd)
	end := pane.Offset()
	if s.Key(input.KeyPgDn); pane.Offset() != end {
		t.Fatal("scrolled past the end")
	}
	s.Pointer(Pointer{Kind: Press, At: image.Pt(300, 60)})
	s.Pointer(Pointer{Kind: Drag, At: image.Pt(300, 90)})
	if pane.Offset() != end-30 {
		t.Fatalf("dragging the text gave offset %d, want %d", pane.Offset(), end-30)
	}
	s.Pointer(Pointer{Kind: Wheel, At: image.Pt(300, 60), Wheel: -1})
	if pane.Offset() >= end-30 {
		t.Fatal("the wheel did not scroll up")
	}
	for _, line := range pane.Lines() {
		if (Text{Size: 14}).Width(line) > pane.textBox().Dx() {
			t.Fatalf("line %q overflows the pane", line)
		}
	}
}

type marks []image.Rectangle

func (m *marks) Mark(rs ...image.Rectangle) { *m = append(*m, rs...) }

func TestDamageFeedsASink(t *testing.T) {
	s, bs := grid(t)
	var m marks
	s.Sink = &m
	s.Focus(bs[2])
	if len(m) == 0 || !slices.ContainsFunc(m, func(r image.Rectangle) bool { return r.Overlaps(bs[2].Shape.Bounds()) }) {
		t.Fatalf("sink got %v", m)
	}
}

func TestTreatmentsKeepTheShape(t *testing.T) {
	mask := Ellipse(image.Rect(0, 0, 60, 40))
	idle := FillMask(mask, color.NRGBA{90, 10, 10, 255})
	skin := Treat(idle, mask, Treatment{Rim: color.NRGBA{255, 80, 60, 255}, Inner: 3, Outer: 6, Hue: 10, Light: 1.4})
	if !skin.Bounds().In(mask.Rect.Inset(-6)) || skin.Bounds() == mask.Rect {
		t.Fatalf("skin bounds %v", skin.Bounds())
	}
	focus := skin.Art(Focus).(*image.NRGBA)
	centre := focus.NRGBAAt(30, 20)
	if centre.R <= 90 || centre.A != 255 {
		t.Fatalf("focus centre %v is not lighter", centre)
	}
	if edge := focus.NRGBAAt(30, 1); edge.R < 160 {
		t.Fatalf("rim %v is not lit", edge)
	}
	if skin.Art(Disabled) == nil || len(Sweep(mask, color.NRGBA{255, 255, 255, 200}, 6, 8)) != 6 || len(Drip(mask, color.NRGBA{200, 0, 0, 255}, 8, 2)) != 8 {
		t.Fatal("missing derived art")
	}
}

// A focus move on a 1280x768 screen repaints two buttons, not the frame.
func BenchmarkFocusMoveAndPaint(b *testing.B) {
	s := NewScreen(blank(1280, 768))
	var ws []*Button
	for i := range 24 {
		shape := AlphaShape(Ellipse(image.Rect(40+(i%6)*200, 40+(i/6)*180, 180+(i%6)*200, 160+(i/6)*180)), 0)
		btn := NewButton("b", shape, PlainSkin(shape, color.NRGBA{100, 0, 0, 255}, color.NRGBA{255, 0, 0, 255}))
		ws = append(ws, btn)
		s.Add(btn)
	}
	s.Paint()
	s.Focus(ws[0])
	s.Paint()
	b.ResetTimer()
	for i := range b.N {
		if i%2 == 0 {
			s.Key(input.KeyRight)
		} else {
			s.Key(input.KeyLeft)
		}
		s.Paint()
	}
}

func BenchmarkHit(b *testing.B) {
	s, _ := grid(&testing.T{})
	b.ResetTimer()
	for range b.N {
		s.Hit(image.Pt(30, 20))
	}
}

func TestActivateRunsAWidgetsAction(t *testing.T) {
	s, bs := grid(t)
	if r := s.Activate(bs[2]); s.Focused() != bs[2] || len(r.Actions) != 1 || r.Actions[0].ID != "c" {
		t.Fatalf("Activate gave %+v", r.Actions)
	}
}
