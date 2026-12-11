package widget

import (
	"image"
	"time"

	"github.com/pridkett/bbs-common/input"
)

// Widget is anything a Screen can hold. Embed Node to get one.
type Widget interface {
	Base() *Node
	// Draw paints the widget in canvas pixels. dst is the raster clipped to
	// the area being repainted, so Draw may paint its whole self.
	Draw(dst *image.NRGBA)
}

// Optional behaviours a widget may add.
type (
	// KeyHandler takes keys while the widget has focus. It reports whether
	// it used the key; unused keys move focus or trigger hotkeys.
	KeyHandler interface{ HandleKey(k input.Key) bool }
	// PointerHandler takes pointer events over the widget, and drags and
	// releases after a press on it.
	PointerHandler interface{ HandlePointer(p Pointer) bool }
	// Activator runs a widget's main action, for its hotkey.
	Activator interface{ Activate() }
	// Extender reports art that reaches past the shape, such as a glow.
	Extender interface{ Extent() image.Rectangle }
	// Animator offers frames for the terminal to loop over the focused
	// widget. snap renders the screen as it now stands in a rectangle, for
	// frames that must restore what lies beneath.
	Animator interface {
		Animation(snap func(image.Rectangle) *image.NRGBA) ([]image.Image, time.Duration)
	}
	// Describer gives a widget's text form for callers without graphics.
	Describer interface{ Describe() Entry }
)

// Direction is an arrow-key direction.
type Direction uint8

const (
	Up Direction = iota
	Down
	Left
	Right
)

// Node is the state every widget shares. Set its exported fields before
// adding the widget to a screen.
type Node struct {
	ID    string
	Shape Shape
	// Hotkey focuses and activates the widget from anywhere on its layer.
	// Letters match either case.
	Hotkey rune
	// Order sorts Tab focus; equal orders keep the order widgets were added.
	Order int
	// Neighbors names the widget an arrow key moves to, overriding the
	// spatial search, by Direction.
	Neighbors [4]string
	// Focusable widgets take focus. Constructors set it.
	Focusable bool

	self             Widget
	screen           *Screen
	disabled, hidden bool
}

// Base returns the node.
func (n *Node) Base() *Node { return n }

// State is how the widget should look now.
func (n *Node) State() State {
	switch {
	case n.disabled:
		return Disabled
	case n.screen != nil && n.screen.pressed == n.self:
		return Pressed
	case n.Focused():
		return Focus
	}
	return Idle
}

// Focused reports whether the widget has the screen's focus.
func (n *Node) Focused() bool { return n.screen != nil && n.screen.focus == n.self && n.self != nil }

// Disabled reports whether the widget ignores input.
func (n *Node) Disabled() bool { return n.disabled }

// SetDisabled greys the widget out and takes focus from it.
func (n *Node) SetDisabled(disabled bool) {
	if n.disabled == disabled {
		return
	}
	n.disabled = disabled
	n.Invalidate()
	if disabled && n.Focused() {
		n.screen.Focus(nil)
	}
}

// Hidden reports whether the widget is left undrawn.
func (n *Node) Hidden() bool { return n.hidden }

// SetHidden hides or shows the widget.
func (n *Node) SetHidden(hidden bool) {
	if n.hidden == hidden {
		return
	}
	n.Invalidate() // where it was
	n.hidden = hidden
	n.Invalidate()
	if hidden && n.Focused() {
		n.screen.Focus(nil)
	}
}

// Invalidate marks the widget for repainting.
func (n *Node) Invalidate() {
	if n.screen != nil && n.self != nil {
		n.screen.Damage(extent(n.self))
	}
}

// Emit queues an action from the widget for the screen's caller.
func (n *Node) Emit(kind ActionKind, value string) {
	if n.screen != nil {
		n.screen.actions = append(n.screen.actions, Action{Kind: kind, ID: n.ID, Widget: n.self, Value: value})
	}
}

// Screen is the screen holding the widget, or nil.
func (n *Node) Screen() *Screen { return n.screen }

func (n *Node) usable() bool { return !n.disabled && !n.hidden }

func extent(w Widget) image.Rectangle {
	r := w.Base().Shape.Bounds()
	if e, ok := w.(Extender); ok {
		r = r.Union(e.Extent())
	}
	return r
}

func center(w Widget) image.Point {
	b := w.Base().Shape.Bounds()
	return b.Min.Add(b.Max).Div(2)
}

// ActionKind says what a widget did.
type ActionKind uint8

const (
	Activate ActionKind = iota + 1 // a button was pressed
	Change                         // a toggle flipped or a value changed
	Submit                         // Enter in a text field
	Cancel                         // Escape: ID is the open dialog's, or "" on the base layer
)

func (k ActionKind) String() string {
	return [...]string{"", "activate", "change", "submit", "cancel"}[k]
}

// Action is a widget's response for the game to handle.
type Action struct {
	Kind   ActionKind
	ID     string
	Widget Widget
	Value  string // a toggle's "on" or "off", a text field's text
}

// PointerKind is what the pointer did.
type PointerKind uint8

const (
	Move    PointerKind = iota // moved with no button held
	Press                      // left button pressed
	Drag                       // moved with the button held
	Release                    // button released
	Wheel                      // wheel step; Pointer.Wheel is -1 up, 1 down
)

// Pointer is a mouse event in canvas pixels.
type Pointer struct {
	Kind  PointerKind
	At    image.Point
	Wheel int
}

// Entry is a widget in text form.
type Entry struct {
	ID, Kind, Label string
	Text            string // a scroll pane's text, a field's value
	Hotkey          rune
	On              bool // a toggle's state
	Disabled        bool
}
