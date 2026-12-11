package widget

import (
	"image"
	"image/color"
	"slices"
	"time"
	"unicode"

	"github.com/pridkett/bbs-common/input"
)

// Screen owns a raster, the widgets on it and their focus. It does no I/O:
// feed it keys and pointer events, then Paint and present the damaged
// rectangles it returns. It is not safe for concurrent use.
type Screen struct {
	// Shade darkens everything beneath an open dialog.
	Shade color.NRGBA
	// Sink, if set, also receives every damaged rectangle as it is marked,
	// such as a kitty.Damage list or a canvas's Mark method, so a host can
	// present with damage it keeps itself.
	Sink interface {
		Mark(rects ...image.Rectangle)
	}

	background *image.NRGBA
	raster     *image.NRGBA
	layers     []*layer

	focus, pressed, capture Widget

	dirty   []image.Rectangle
	actions []Action
}

type layer struct {
	dialog  *Dialog
	widgets []Widget
	saved   Widget // focus beneath, restored on close
}

// Result is what an event did: actions for the game and the rectangles
// it damaged. Paint repaints them.
type Result struct {
	Actions []Action
	Damage  []image.Rectangle
	Handled bool
}

// NewScreen makes a screen the size of background, which is drawn beneath
// every widget. The whole screen starts damaged.
func NewScreen(background image.Image) *Screen {
	bg := image.NewNRGBA(background.Bounds().Sub(background.Bounds().Min))
	Over(bg, Place(background, image.Point{}))
	for i := 3; i < len(bg.Pix); i += 4 {
		bg.Pix[i] = 0xff // the canvas is opaque
	}
	s := &Screen{
		Shade:      color.NRGBA{A: 150},
		background: bg,
		raster:     image.NewNRGBA(bg.Rect),
		layers:     []*layer{{}},
	}
	s.Damage(bg.Rect)
	return s
}

// Bounds is the canvas rectangle.
func (s *Screen) Bounds() image.Rectangle { return s.raster.Rect }

// Raster is the canvas as last painted.
func (s *Screen) Raster() *image.NRGBA { return s.raster }

// SetBackground replaces the art beneath the widgets and damages it all.
func (s *Screen) SetBackground(background image.Image) {
	Over(s.background, Place(background, image.Point{}))
	s.Damage(s.background.Rect)
}

// Add puts widgets on the base layer, above those added before.
func (s *Screen) Add(ws ...Widget) {
	for _, w := range ws {
		s.attach(w)
		s.layers[0].widgets = append(s.layers[0].widgets, w)
		w.Base().Invalidate()
	}
}

func (s *Screen) attach(w Widget) {
	n := w.Base()
	n.self, n.screen = w, s
	if n.Shape == nil {
		n.Shape = Rect(image.Rectangle{})
	}
}

// Open shows a dialog over everything, shading what lies beneath. Focus
// and pointer input stay inside it until Close.
func (s *Screen) Open(d *Dialog) {
	s.attach(d)
	for _, w := range d.children {
		s.attach(w)
	}
	s.layers = append(s.layers, &layer{dialog: d, widgets: d.children, saved: s.focus})
	s.focus = nil
	s.Damage(s.raster.Rect)
	if f := s.focusables(); len(f) > 0 {
		s.Focus(f[0])
	}
}

// Close removes the top dialog and gives focus back to where it was.
func (s *Screen) Close() {
	if len(s.layers) == 1 {
		return
	}
	top := s.layers[len(s.layers)-1]
	s.layers = s.layers[:len(s.layers)-1]
	s.focus, s.pressed, s.capture = nil, nil, nil
	s.Damage(s.raster.Rect)
	if top.saved != nil && top.saved.Base().usable() {
		s.Focus(top.saved)
	}
}

// Dialog is the open dialog, or nil.
func (s *Screen) Dialog() *Dialog { return s.layers[len(s.layers)-1].dialog }

// Focused is the widget with focus, or nil.
func (s *Screen) Focused() Widget { return s.focus }

// Focus moves focus to w, which must be on the top layer, or clears it.
func (s *Screen) Focus(w Widget) {
	if w == s.focus {
		return
	}
	if w != nil && (!w.Base().Focusable || !w.Base().usable() || !s.onTop(w)) {
		return
	}
	old := s.focus
	s.focus = w
	if old != nil {
		old.Base().Invalidate()
	}
	if w != nil {
		w.Base().Invalidate()
	}
}

// Activate focuses w and runs its main action, as its hotkey would, for
// hosts that pick widgets some other way, such as a text menu.
func (s *Screen) Activate(w Widget) Result {
	start := len(s.dirty)
	s.Focus(w)
	if a, ok := w.(Activator); ok && s.focus == w {
		a.Activate()
	}
	return s.result(start, true)
}

// FocusID focuses the widget with an ID on the top layer.
func (s *Screen) FocusID(id string) {
	if w := s.Find(id); w != nil {
		s.Focus(w)
	}
}

// Find is the widget on the top layer with an ID, or nil.
func (s *Screen) Find(id string) Widget {
	for _, w := range s.top().widgets {
		if w.Base().ID == id {
			return w
		}
	}
	return nil
}

func (s *Screen) top() *layer { return s.layers[len(s.layers)-1] }

func (s *Screen) onTop(w Widget) bool { return slices.Contains(s.top().widgets, w) }

// focusables is the top layer's focus ring in Tab order.
func (s *Screen) focusables() []Widget {
	var out []Widget
	for _, w := range s.top().widgets {
		if n := w.Base(); n.Focusable && n.usable() {
			out = append(out, w)
		}
	}
	slices.SortStableFunc(out, func(a, b Widget) int { return a.Base().Order - b.Base().Order })
	return out
}

// Damage marks a rectangle for repainting.
func (s *Screen) Damage(r image.Rectangle) {
	r = r.Intersect(s.raster.Rect)
	if !r.Empty() {
		s.dirty = append(s.dirty, r)
		if s.Sink != nil {
			s.Sink.Mark(r)
		}
	}
}

// Key handles a keyboard key. The focused widget sees it first; then Tab,
// arrows, hotkeys and Escape.
func (s *Screen) Key(k input.Key) Result {
	start := len(s.dirty)
	s.release()
	handled := false
	if s.focus != nil {
		if h, ok := s.focus.(KeyHandler); ok {
			handled = h.HandleKey(k)
		}
	}
	if !handled {
		handled = s.navigate(k)
	}
	return s.result(start, handled)
}

func (s *Screen) navigate(k input.Key) bool {
	switch k {
	case input.KeyTab:
		s.cycle(1)
	case input.KeyBackTab:
		s.cycle(-1)
	case input.KeyUp:
		s.Move(Up)
	case input.KeyDown:
		s.Move(Down)
	case input.KeyLeft:
		s.Move(Left)
	case input.KeyRight:
		s.Move(Right)
	case input.KeyEsc:
		id := ""
		if d := s.Dialog(); d != nil {
			id = d.ID
		}
		s.actions = append(s.actions, Action{Kind: Cancel, ID: id})
	default:
		if !k.IsRune() || k < ' ' {
			return false
		}
		r := unicode.ToUpper(k.Rune())
		for _, w := range s.focusables() {
			if hk := w.Base().Hotkey; hk != 0 && unicode.ToUpper(hk) == r {
				s.Focus(w)
				if a, ok := w.(Activator); ok {
					a.Activate()
				}
				return true
			}
		}
		return false
	}
	return true
}

func (s *Screen) cycle(step int) {
	ring := s.focusables()
	if len(ring) == 0 {
		return
	}
	i := slices.Index(ring, s.focus)
	if i < 0 {
		if step > 0 {
			i = -1
		} else {
			i = 0
		}
	}
	s.Focus(ring[(i+step+len(ring))%len(ring)])
}

// Move shifts focus to the nearest widget in a direction: the one whose
// centre lies that way, scored by distance along the direction plus twice
// the distance across it. Node.Neighbors overrides the search.
func (s *Screen) Move(d Direction) {
	ring := s.focusables()
	if s.focus == nil {
		if len(ring) > 0 {
			s.Focus(ring[0])
		}
		return
	}
	if id := s.focus.Base().Neighbors[d]; id != "" {
		if w := s.Find(id); w != nil && w.Base().Focusable && w.Base().usable() {
			s.Focus(w)
		}
		return
	}
	from := s.focus.Base().Shape.Bounds()
	c := center(s.focus)
	var best Widget
	bestScore := 0
	for _, w := range ring {
		if w == s.focus {
			continue
		}
		b := w.Base().Shape.Bounds()
		o := center(w)
		var along, across int
		switch d {
		case Up:
			along, across = c.Y-o.Y, gap(from.Min.X, from.Max.X, b.Min.X, b.Max.X)
		case Down:
			along, across = o.Y-c.Y, gap(from.Min.X, from.Max.X, b.Min.X, b.Max.X)
		case Left:
			along, across = c.X-o.X, gap(from.Min.Y, from.Max.Y, b.Min.Y, b.Max.Y)
		case Right:
			along, across = o.X-c.X, gap(from.Min.Y, from.Max.Y, b.Min.Y, b.Max.Y)
		}
		if along <= 0 {
			continue
		}
		if score := along + 2*across; best == nil || score < bestScore {
			best, bestScore = w, score
		}
	}
	if best != nil {
		s.Focus(best)
	}
}

// gap is the distance between two spans, zero when they overlap.
func gap(a0, a1, b0, b1 int) int {
	switch {
	case b1 <= a0:
		return a0 - b1
	case b0 >= a1:
		return b0 - a1
	}
	return 0
}

// Pointer handles a mouse event in canvas pixels. Hovering moves focus;
// a press captures the widget under it for later drags and the release.
func (s *Screen) Pointer(p Pointer) Result {
	start := len(s.dirty)
	handled := false
	switch p.Kind {
	case Move:
		s.release()
		if w := s.Hit(p.At); w != nil {
			s.Focus(w)
			handled = s.send(w, p)
		}
	case Press:
		s.release()
		if w := s.Hit(p.At); w != nil {
			s.Focus(w)
			s.capture, s.pressed = w, w
			w.Base().Invalidate()
			s.send(w, p)
			handled = true
		}
	case Drag:
		if s.capture != nil {
			handled = s.send(s.capture, p)
		}
	case Release:
		if s.capture != nil {
			handled = s.send(s.capture, p)
		}
		s.release()
	case Wheel:
		if w := s.Hit(p.At); w != nil {
			handled = s.send(w, p)
		} else if s.focus != nil {
			handled = s.send(s.focus, p)
		}
	}
	return s.result(start, handled)
}

func (s *Screen) send(w Widget, p Pointer) bool {
	if h, ok := w.(PointerHandler); ok {
		return h.HandlePointer(p)
	}
	return false
}

// release ends a press. Terminals without drag tracking never report the
// release, so the next event ends it instead.
func (s *Screen) release() {
	if s.pressed != nil {
		s.pressed.Base().Invalidate()
	}
	s.pressed, s.capture = nil, nil
}

// Hit is the topmost usable widget on the top layer whose shape contains p.
// It checks bounds before masks, so it costs little per widget.
func (s *Screen) Hit(p image.Point) Widget {
	ws := s.top().widgets
	for i := len(ws) - 1; i >= 0; i-- {
		w := ws[i]
		n := w.Base()
		if !n.usable() {
			continue
		}
		if _, ok := w.(PointerHandler); !ok && !n.Focusable {
			continue
		}
		if n.Shape.Contains(p) {
			return w
		}
	}
	return nil
}

func (s *Screen) result(start int, handled bool) Result {
	r := Result{Actions: s.actions, Handled: handled || len(s.actions) > 0}
	s.actions = nil
	if start < len(s.dirty) {
		r.Damage = merge(slices.Clone(s.dirty[start:]))
	}
	return r
}

// Pending reports whether anything awaits Paint.
func (s *Screen) Pending() bool { return len(s.dirty) > 0 }

// Paint repaints the damaged rectangles and returns the raster and them.
// It draws only widgets that overlap each rectangle.
func (s *Screen) Paint() (*image.NRGBA, []image.Rectangle) {
	damage := merge(s.dirty)
	s.dirty = nil
	for _, r := range damage {
		s.paint(s.raster, r)
	}
	return s.raster, damage
}

// paint renders the scene in r into dst.
func (s *Screen) paint(dst *image.NRGBA, r image.Rectangle) {
	clip := dst.SubImage(r).(*image.NRGBA)
	copy2D(clip, s.background, r)
	for i, l := range s.layers {
		if i > 0 {
			fillRect(clip, r, s.Shade)
			if extent(l.dialog).Overlaps(r) {
				l.dialog.Draw(clip)
			}
		}
		for _, w := range l.widgets {
			if !w.Base().hidden && extent(w).Overlaps(r) {
				w.Draw(clip)
			}
		}
	}
}

// Snapshot renders the scene in r into a new image, without touching the
// raster.
func (s *Screen) Snapshot(r image.Rectangle) *image.NRGBA {
	r = r.Intersect(s.raster.Rect)
	img := image.NewNRGBA(r)
	s.paint(img, r)
	return img
}

// Animation is the focused widget's terminal-side loop, if it has one.
// A host restarts it after every present, which stops it.
func (s *Screen) Animation() ([]image.Image, time.Duration) {
	if s.focus == nil {
		return nil, 0
	}
	a, ok := s.focus.(Animator)
	if !ok {
		return nil, 0
	}
	return a.Animation(s.Snapshot)
}

// Describe lists the top layer in text form, for callers without graphics:
// a dialog first, then widgets in Tab order, then static text.
func (s *Screen) Describe() []Entry {
	var out []Entry
	if d := s.Dialog(); d != nil {
		out = append(out, d.Describe())
	}
	seen := map[Widget]bool{}
	for _, w := range s.focusables() {
		seen[w] = true
		if d, ok := w.(Describer); ok {
			out = append(out, d.Describe())
		}
	}
	for _, w := range s.top().widgets {
		if d, ok := w.(Describer); ok && !seen[w] && !w.Base().hidden {
			out = append(out, d.Describe())
		}
	}
	return out
}

func copy2D(dst, src *image.NRGBA, r image.Rectangle) {
	r = r.Intersect(src.Rect).Intersect(dst.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		copy(dst.Pix[dst.PixOffset(r.Min.X, y):dst.PixOffset(r.Max.X, y)], src.Pix[src.PixOffset(r.Min.X, y):])
	}
}

// merge joins overlapping rectangles, and everything into one box once
// there are many, so a present sends few patches.
func merge(rs []image.Rectangle) []image.Rectangle {
	for changed := true; changed; {
		changed = false
		for i := 0; i < len(rs); i++ {
			for j := i + 1; j < len(rs); j++ {
				if rs[i].Overlaps(rs[j]) || rs[i].In(rs[j]) || rs[j].In(rs[i]) {
					rs[i] = rs[i].Union(rs[j])
					rs = slices.Delete(rs, j, j+1)
					changed = true
					j--
				}
			}
		}
	}
	if len(rs) > 8 {
		var all image.Rectangle
		for _, r := range rs {
			all = all.Union(r)
		}
		return []image.Rectangle{all}
	}
	return rs
}
