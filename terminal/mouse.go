package terminal

import "github.com/pridkett/bbs-common/input"

// MouseEvent is a cell-based SGR mouse report. Coordinates are 1-based, as
// they are on the wire. Button retains the protocol's modifier/motion bits.
type MouseEvent = input.MouseEvent

// ParseSGRMouse parses a report body without its leading ESC byte, such as
// [<0;18;12M.
func ParseSGRMouse(sequence []byte) (MouseEvent, bool) { return input.ParseSGRMouse(sequence) }
