package input

import (
	"strconv"
	"strings"
)

// MouseModifiers are the Shift, Meta and Control bits of a button code.
const MouseModifiers = 4 | 8 | 16

// MouseEvent is a cell-based SGR mouse report. Coordinates are 1-based, as
// they are on the wire. Button keeps the protocol's modifier and motion bits.
type MouseEvent struct {
	Button  int
	Column  int
	Row     int
	Pressed bool
	Motion  bool
}

// ParseSGRMouse parses a report without its leading ESC byte, such as
// "[<0;18;12M". SGR reports are bounded and use decimal cell coordinates.
func ParseSGRMouse(sequence []byte) (MouseEvent, bool) {
	if len(sequence) < 7 || sequence[0] != '[' || sequence[1] != '<' {
		return MouseEvent{}, false
	}
	final := sequence[len(sequence)-1]
	if final != 'M' && final != 'm' {
		return MouseEvent{}, false
	}
	parts := strings.Split(string(sequence[2:len(sequence)-1]), ";")
	if len(parts) != 3 {
		return MouseEvent{}, false
	}
	values := [3]int{}
	for i, part := range parts {
		if part == "" {
			return MouseEvent{}, false
		}
		for _, digit := range part {
			if digit < '0' || digit > '9' {
				return MouseEvent{}, false
			}
		}
		value, err := strconv.Atoi(part)
		if err != nil || value < 0 || (i == 0 && value > 255) || (i > 0 && value == 0) {
			return MouseEvent{}, false
		}
		values[i] = value
	}
	return MouseEvent{
		Button: values[0], Column: values[1], Row: values[2],
		Pressed: final == 'M', Motion: values[0]&32 != 0,
	}, true
}

// Key packs the event into a Key: a left press, wheel step, hover, drag or
// left release. Other buttons return KeyNone.
func (e MouseEvent) Key() Key {
	if !e.Pressed {
		if e.Button&^MouseModifiers == 0 {
			return mouseEvent(mouseReleaseKind, e.Column, e.Row)
		}
		return KeyNone
	}
	return MouseKey(e.Button, e.Column, e.Row)
}

const (
	mousePressKind = iota
	mouseWheelUpKind
	mouseWheelDownKind
	mouseHoverKind
	mouseDragKind
	mouseReleaseKind
)

// MouseKey packs a pressed or moving button code, as an X10 or SGR report
// gives it, at a 1-based cell.
func MouseKey(button, col, row int) Key {
	if button&^MouseModifiers == 32 {
		return mouseEvent(mouseDragKind, col, row)
	}
	switch button {
	case 0:
		return mouseEvent(mousePressKind, col, row)
	case 35: // Motion bit plus the no-button code.
		return mouseEvent(mouseHoverKind, col, row)
	case 64:
		return mouseEvent(mouseWheelUpKind, col, row)
	case 65:
		return mouseEvent(mouseWheelDownKind, col, row)
	default:
		return KeyNone
	}
}

func mouseEvent(kind, col, row int) Key {
	if col < 1 || row < 1 || col > 4095 || row > 4095 {
		return KeyNone
	}
	return -Key(kind<<24 | row<<12 | col)
}

// Mouse reports a left-button press or wheel step and its 1-based cell.
// Wheel is -1 for up, 1 for down and 0 for a press.
func (k Key) Mouse() (col, row, wheel int, ok bool) {
	switch k.mouseKind() {
	case mousePressKind:
	case mouseWheelUpKind:
		wheel = -1
	case mouseWheelDownKind:
		wheel = 1
	default:
		return 0, 0, 0, false
	}
	col, row = k.mouseCell()
	return col, row, wheel, true
}

// MouseHover reports the 1-based cell of a pointer move with no button held.
func (k Key) MouseHover() (col, row int, ok bool) { return k.mousePosition(mouseHoverKind) }

// MouseDrag reports the 1-based cell of a move with the left button held.
func (k Key) MouseDrag() (col, row int, ok bool) { return k.mousePosition(mouseDragKind) }

// MouseRelease reports the 1-based cell where the left button was released.
func (k Key) MouseRelease() (col, row int, ok bool) { return k.mousePosition(mouseReleaseKind) }

// IsMouseMotion reports whether k is a drag or release, which programs often
// only want while dragging.
func (k Key) IsMouseMotion() bool {
	kind := k.mouseKind()
	return kind == mouseDragKind || kind == mouseReleaseKind
}

func (k Key) mouseKind() int {
	if k >= KeyNone {
		return -1
	}
	return int(-k) >> 24
}

func (k Key) mouseCell() (col, row int) {
	v := int(-k)
	return v & 4095, (v >> 12) & 4095
}

func (k Key) mousePosition(kind int) (col, row int, ok bool) {
	if k.mouseKind() != kind {
		return 0, 0, false
	}
	col, row = k.mouseCell()
	return col, row, true
}
