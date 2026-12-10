package terminal

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mattn/go-runewidth"

	"github.com/pridkett/bbs-common/ansi"
	"github.com/pridkett/bbs-common/cp437"
)

const Reset = ansi.Reset
const Clear = ansi.Clear

type Profile struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
	// CellWidth and CellHeight are the client's character cell in pixels
	// when it reported one (for example in an SSH pty-req); zero means
	// unknown. A cell size stays valid when the grid is resized or a door
	// forces its own dimensions.
	CellWidth  int `json:"cell_width,omitempty"`
	CellHeight int `json:"cell_height,omitempty"`
}

// PixelSize is the window's size in pixels for this grid, or zeros when the
// client reported no cell size. It suits the X and Y of a PTY's winsize.
func (p Profile) PixelSize() (width, height int) {
	if p.CellWidth <= 0 || p.CellHeight <= 0 || p.Cols <= 0 || p.Rows <= 0 {
		return 0, 0
	}
	return min(p.Cols*p.CellWidth, 65535), min(p.Rows*p.CellHeight, 65535)
}

// CellSize derives a cell size from a window's pixel size and the grid it
// was measured with. It returns zeros when either is missing or the result
// is implausible (outside 2 to 255 pixels on an axis).
func CellSize(cols, rows, width, height int) (cellWidth, cellHeight int) {
	if cols <= 0 || rows <= 0 || width <= 0 || height <= 0 {
		return 0, 0
	}
	cellWidth, cellHeight = width/cols, height/rows
	if cellWidth < 2 || cellHeight < 2 || cellWidth > 255 || cellHeight > 255 {
		return 0, 0
	}
	return cellWidth, cellHeight
}

func NewProfile(cols, rows int) (Profile, error) {
	if cols < 40 || cols > 240 || rows < 20 || rows > 100 {
		return Profile{}, fmt.Errorf("terminal dimensions must be 40–240 columns and 20–100 rows")
	}
	return Profile{Cols: cols, Rows: rows}, nil
}

type RenderContext struct {
	Profile Profile
	Tokens  map[string]string
	Scheme  map[int]byte
	NoColor bool
}

var DefaultScheme = [10]byte{15, 7, 13, 11, 9, 14, 31, 12, 142, 10}

// Attribute renders a complete DOS attribute: foreground, background and blink.
func Attribute(a byte) string { return ansi.Attribute(a) }

// StripANSIColors removes ANSI SGR sequences while preserving cursor, clear,
// and other terminal control sequences used by the full-screen interface.
func StripANSIColors(s string) string { return ansi.StripColors(s) }

// StripANSISequences removes terminal control sequences for terminals without ANSI support.
func StripANSISequences(s string) string { return ansi.StripSequences(s) }

// Color maps DOS BGR color numbers to ANSI SGR. 16–23 select backgrounds.
func Color(n int) string { return ansi.Color(n) }

// Render interprets only trusted templates. Token values are inserted literally.
func Render(s string, c RenderContext) string { return render(s, c, false) }

// RenderScreen additionally permits layout actions in trusted screen documents.
// Inline prompts/titles use Render; inserted token values remain literal in both.
func RenderScreen(s string, c RenderContext) string { return render(s, c, true) }

func render(s string, c RenderContext, screen bool) string {
	var b strings.Builder
	attribute := byte(7)
	for i := 0; i < len(s); {
		if s[i] == '|' && i+2 < len(s) && s[i+1] >= '0' && s[i+1] <= '9' && s[i+2] >= '0' && s[i+2] <= '9' {
			n, _ := strconv.Atoi(s[i+1 : i+3])
			if n < 24 {
				if n < 16 {
					attribute = attribute&0xf0 | byte(n)
				} else {
					attribute = attribute&15 | byte(n-16)<<4
				}
				if !c.NoColor {
					b.WriteString(Attribute(attribute))
				}
			}
			i += 3
			continue
		}
		if s[i] == '^' && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9' {
			index := int(s[i+1] - '0')
			attribute = DefaultScheme[index]
			if n, ok := c.Scheme[index]; ok {
				attribute = n
			}
			if !c.NoColor {
				b.WriteString(Attribute(attribute))
			}
			i += 2
			continue
		}
		if s[i] == '%' && i+2 < len(s) {
			key := strings.ToUpper(s[i+1 : i+3])
			if v, ok := c.Tokens[key]; ok {
				value, next := mciField(Plain(v), s, i+3)
				b.WriteString(value)
				i = next
				continue
			}
			if screen {
				if value, used := mciScreenCode(s[i:], key, c.Profile); used > 0 {
					b.WriteString(value)
					i += used
					continue
				}
			}
		}
		if screen && s[i] == '\t' {
			b.WriteString("     ")
			i++
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// PrintMain accepts one/two digit widths. Left/right fields clip; centering
// only pads, matching its distinct legacy behavior. Widths count terminal cells.
func mciField(value, source string, next int) (string, int) {
	if next+1 >= len(source) || !strings.ContainsRune("{}#", rune(source[next])) || source[next+1] < '0' || source[next+1] > '9' {
		return value, next
	}
	mode := source[next]
	width := int(source[next+1] - '0')
	next += 2
	if next < len(source) && source[next] >= '0' && source[next] <= '9' {
		width = width*10 + int(source[next]-'0')
		next++
	}
	if width == 0 {
		return value, next
	}
	if mode != '#' {
		value = runewidth.Truncate(value, width, "")
	}
	padding := max(0, width-runewidth.StringWidth(value))
	switch mode {
	case '{':
		value += strings.Repeat(" ", padding)
	case '}':
		value = strings.Repeat(" ", padding) + value
	case '#':
		value = strings.Repeat(" ", (padding+1)/2) + value + strings.Repeat(" ", padding/2)
	}
	return value, next
}

func mciScreenCode(source, key string, p Profile) (string, int) {
	switch key {
	case "LF":
		return "\r\n", 3
	case "CL":
		return Clear, 3
	case "XY":
		if len(source) < 9 || source[5] != ';' || source[8] != '%' {
			return "", 0
		}
		for _, i := range []int{3, 4, 6, 7} {
			if source[i] < '0' || source[i] > '9' {
				return "", 0
			}
		}
		x := int(source[3]-'0')*10 + int(source[4]-'0')
		y := int(source[6]-'0')*10 + int(source[7]-'0')
		if _, e := NewProfile(p.Cols, p.Rows); e != nil {
			p = Profile{Cols: 80, Rows: 25}
		}
		if x > p.Cols {
			x = 0
		}
		if y > p.Rows {
			y = 0
		}
		switch {
		case x > 0 && y > 0:
			return fmt.Sprintf("\x1b[%d;%dH", y, x), 9
		case x > 0:
			return fmt.Sprintf("\x1b[%dG", x), 9
		case y > 0:
			return fmt.Sprintf("\x1b[%dd", y), 9
		default:
			return "", 9
		}
	}
	return "", 0
}

// Plain makes untrusted single-line text safe for terminal output. It intentionally
// does not evaluate caret, pipe, MCI, ANSI or OSC sequences.
func Plain(s string) string { return ansi.Plain(s) }

// DecodeCP437 converts CP437 bytes to UTF-8, keeping control bytes.
func DecodeCP437(data []byte) string { return cp437.Decode(data) }
