package terminal

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

// ansiScreen deliberately implements static screen drawing, not a terminal.
// Unknown controls and scrolling fail closed so Select can use its compact UI
// without ever sending artwork whose screen geometry it cannot reproduce.
type ansiScreen struct {
	width, height int
	cells         []ansiCell
}

type ansiCell struct {
	text, sgr    string
	continuation bool
}

type screenSGR struct {
	foreground, background string
	flags                  uint16
}

func (s screenSGR) sequence() string {
	parts := []string{"0"}
	for n := 1; n <= 9; n++ {
		if s.flags&(1<<n) != 0 {
			parts = append(parts, strconv.Itoa(n))
		}
	}
	if s.foreground != "" {
		parts = append(parts, s.foreground)
	}
	if s.background != "" {
		parts = append(parts, s.background)
	}
	return "\x1b[" + strings.Join(parts, ";") + "m"
}

func (s *screenSGR) apply(params []int) error {
	for i := 0; i < len(params); i++ {
		n := params[i]
		switch {
		case n == 0:
			*s = screenSGR{}
		case n >= 1 && n <= 9:
			s.flags |= 1 << n
		case n == 22:
			s.flags &^= 1<<1 | 1<<2
		case n == 23:
			s.flags &^= 1 << 3
		case n == 24:
			s.flags &^= 1 << 4
		case n == 25:
			s.flags &^= 1<<5 | 1<<6
		case n == 27:
			s.flags &^= 1 << 7
		case n == 28:
			s.flags &^= 1 << 8
		case n == 29:
			s.flags &^= 1 << 9
		case n == 39:
			s.foreground = ""
		case n == 49:
			s.background = ""
		case n >= 30 && n <= 37 || n >= 90 && n <= 97:
			s.foreground = strconv.Itoa(n)
		case n >= 40 && n <= 47 || n >= 100 && n <= 107:
			s.background = strconv.Itoa(n)
		case n == 38 || n == 48:
			count := 0
			if i+1 < len(params) {
				if params[i+1] == 5 {
					count = 2
				}
				if params[i+1] == 2 {
					count = 4
				}
			}
			if count == 0 || i+count >= len(params) {
				return fmt.Errorf("unsupported extended SGR")
			}
			codes := []string{strconv.Itoa(n)}
			for j := 1; j <= count; j++ {
				if params[i+j] > 255 {
					return fmt.Errorf("invalid extended SGR")
				}
				codes = append(codes, strconv.Itoa(params[i+j]))
			}
			if n == 38 {
				s.foreground = strings.Join(codes, ";")
			} else {
				s.background = strings.Join(codes, ";")
			}
			i += count
		default:
			return fmt.Errorf("unsupported SGR %d", n)
		}
	}
	return nil
}

func rasterizeANSI(text string, width, height int) (*ansiScreen, error) {
	if width < 1 || width > 240 || height < 1 || height > 100 {
		return nil, fmt.Errorf("invalid ANSI artwork dimensions")
	}
	if len(text) > 1024*1024 || !utf8.ValidString(text) {
		return nil, fmt.Errorf("invalid ANSI artwork size or encoding")
	}
	s := &ansiScreen{width: width, height: height, cells: make([]ansiCell, width*height)}
	x, y, savedX, savedY := 0, 0, 0, 0
	style, savedStyle := screenSGR{}, screenSGR{}
	sgr := style.sequence()
	erase := func(start, end int) {
		for index := start; index < end; index++ {
			s.cells[index] = ansiCell{text: " ", sgr: sgr}
		}
	}
	erase(0, len(s.cells))
	clearGlyph := func(index int) {
		if s.cells[index].continuation && index%width > 0 {
			s.cells[index-1] = ansiCell{text: " ", sgr: sgr}
		}
		if index+1 < len(s.cells) && (index+1)%width != 0 && s.cells[index+1].continuation {
			s.cells[index+1] = ansiCell{text: " ", sgr: sgr}
		}
		s.cells[index] = ansiCell{text: " ", sgr: sgr}
	}
	for offset := 0; offset < len(text); {
		if text[offset] == '\x1b' {
			if offset+1 >= len(text) {
				return nil, fmt.Errorf("incomplete ANSI escape")
			}
			code := text[offset+1]
			offset += 2
			if code == '7' {
				savedX, savedY, savedStyle = x, y, style
				continue
			}
			if code == '8' {
				x, y, style = savedX, savedY, savedStyle
				sgr = style.sequence()
				continue
			}
			if code != '[' {
				return nil, fmt.Errorf("unsupported ANSI escape")
			}
			start := offset
			for offset < len(text) && (text[offset] >= '0' && text[offset] <= '9' || text[offset] == ';') {
				offset++
			}
			if offset >= len(text) || offset-start > 64 {
				return nil, fmt.Errorf("invalid ANSI sequence")
			}
			parts := strings.Split(text[start:offset], ";")
			if len(parts) > 16 {
				return nil, fmt.Errorf("too many ANSI parameters")
			}
			params := make([]int, len(parts))
			for i, part := range parts {
				if part == "" {
					continue
				}
				v, err := strconv.Atoi(part)
				if err != nil || v > 9999 {
					return nil, fmt.Errorf("invalid ANSI parameter")
				}
				params[i] = v
			}
			final := text[offset]
			offset++
			n := max(1, params[0])
			// A cursor operation cancels pending autowrap. SGR alone does not.
			if final != 'm' {
				x = min(x, width-1)
			}
			switch final {
			case 'm':
				if err := style.apply(params); err != nil {
					return nil, err
				}
				sgr = style.sequence()
			case 'H', 'f':
				if len(params) > 2 {
					return nil, fmt.Errorf("invalid cursor position")
				}
				y, x = n-1, 0
				if len(params) == 2 {
					x = max(1, params[1]) - 1
				}
			case 'A':
				y = max(0, y-n)
			case 'B', 'e':
				y += n
			case 'C', 'a':
				x += n
			case 'D':
				x = max(0, x-n)
			case 'E':
				y += n
				x = 0
			case 'F':
				y = max(0, y-n)
				x = 0
			case 'G', '`':
				x = n - 1
			case 'd':
				y = n - 1
			case 's':
				savedX, savedY = x, y
			case 'u':
				x, y = savedX, savedY
			case 'J', 'K':
				if len(params) != 1 || params[0] > 2 {
					return nil, fmt.Errorf("unsupported erase mode")
				}
				start, end := 0, len(s.cells)
				if final == 'K' {
					start, end = y*width, (y+1)*width
				}
				if params[0] == 0 {
					start = y*width + x
				}
				if params[0] == 1 {
					end = y*width + x + 1
				}
				// Erasing half of a wide glyph erases the whole glyph.
				if start < len(s.cells) && s.cells[start].continuation {
					start--
				}
				if end < len(s.cells) && s.cells[end].continuation {
					end++
				}
				erase(start, end)
			default:
				return nil, fmt.Errorf("unsupported ANSI control %q", final)
			}
			if x < 0 || x > width || x == width && final != 'm' || y < 0 || y >= height {
				return nil, fmt.Errorf("ANSI cursor outside artwork grid")
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(text[offset:])
		offset += size
		switch r {
		case '\r':
			x = 0
			continue
		case '\n':
			x = min(x, width-1)
			y++
			if y >= height {
				return nil, fmt.Errorf("ANSI artwork scrolls")
			}
			continue
		case '\t':
			x = (x/8 + 1) * 8
			if x >= width {
				return nil, fmt.Errorf("ANSI tab outside artwork grid")
			}
			continue
		case '\b':
			x = max(0, min(x, width-1)-1)
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return nil, fmt.Errorf("unsupported artwork control")
		}
		w := runewidth.RuneWidth(r)
		if w == 0 {
			index := y*width + x - 1
			if x > 0 {
				if s.cells[index].continuation {
					index--
				}
				s.cells[index].text += string(r)
			}
			continue
		}
		if x >= width {
			x = 0
			y++
		}
		if y >= height || x+w > width {
			return nil, fmt.Errorf("ANSI text outside artwork grid")
		}
		index := y*width + x
		clearGlyph(index)
		if w == 2 {
			clearGlyph(index + 1)
		}
		s.cells[index] = ansiCell{text: string(r), sgr: sgr}
		if w == 2 {
			s.cells[index+1] = ansiCell{sgr: sgr, continuation: true}
		}
		x += w
	}
	return s, nil
}

// render uses absolute row positions with autowrap disabled, including the last
// cell. Repainting from the immutable base restores all original SGR attributes.
func (s *ansiScreen) render(h Hotspot) string {
	return s.renderAt(h, 1, 1)
}

func (s *ansiScreen) renderAt(h Hotspot, row, col int) string {
	var out strings.Builder
	out.WriteString("\x1b[?7l")
	bounds := h.Bounds
	if h.Highlight.Bounds != nil {
		bounds = *h.Highlight.Bounds
	}
	for y := 0; y < s.height; y++ {
		fmt.Fprintf(&out, "\x1b[%d;%dH", y+row, col)
		last := ""
		for x := 0; x < s.width; x++ {
			cell := s.cells[y*s.width+x]
			if cell.continuation {
				continue
			}
			sgr := cell.sgr
			highlight := bounds.contains(x+1, y+1)
			if x+1 < s.width && s.cells[y*s.width+x+1].continuation {
				highlight = highlight || bounds.contains(x+2, y+1)
			}
			if highlight {
				sgr += h.highlightSGR()
			}
			if sgr != last {
				out.WriteString(sgr)
				last = sgr
			}
			out.WriteString(cell.text)
		}
	}
	out.WriteString(Reset + "\x1b[?7h")
	return out.String()
}

// StaticArtwork renders a static ANSI screen without interaction. Unsupported
// controls or out-of-screen positions return an error before anything is sent.
func StaticArtwork(art string, profile Profile) (string, error) {
	if _, err := NewProfile(profile.Cols, profile.Rows); err != nil {
		return "", err
	}
	panel, err := NewArtworkPanel(art, profile.Cols, profile.Rows)
	if err != nil {
		return "", err
	}
	return panel.At(1, 1), nil
}

// ArtworkPanel is a parsed static ANSI illustration with a fixed cell area.
type ArtworkPanel struct{ screen *ansiScreen }

func NewArtworkPanel(art string, cols, rows int) (*ArtworkPanel, error) {
	screen, err := rasterizeANSI(art, cols, rows)
	if err != nil {
		return nil, err
	}
	return &ArtworkPanel{screen}, nil
}

func (p *ArtworkPanel) At(row, col int) string {
	return p.screen.renderAt(Hotspot{}, row, col)
}

// frame is the styled screen for one highlighted hotspot: each cell's text
// and its complete SGR. renderChanges compares two frames.
func (s *ansiScreen) frame(h Hotspot) []ansiCell {
	bounds := h.Bounds
	if h.Highlight.Bounds != nil {
		bounds = *h.Highlight.Bounds
	}
	out := make([]ansiCell, len(s.cells))
	for y := 0; y < s.height; y++ {
		for x := 0; x < s.width; x++ {
			cell := s.cells[y*s.width+x]
			if !cell.continuation {
				highlight := bounds.contains(x+1, y+1)
				if x+1 < s.width && s.cells[y*s.width+x+1].continuation {
					highlight = highlight || bounds.contains(x+2, y+1)
				}
				if highlight {
					cell.sgr += h.highlightSGR()
				}
			}
			out[y*s.width+x] = cell
		}
	}
	return out
}

// renderChanges redraws only the cells that differ between two frames of
// this screen, one span per changed row. A lightbar move then costs the
// two highlights instead of the whole screen, which matters on a slow line.
// It returns "" when nothing changed.
func (s *ansiScreen) renderChanges(previous, next []ansiCell) string {
	var out strings.Builder
	for y := 0; y < s.height; y++ {
		first, last := -1, -1
		for x := 0; x < s.width; x++ {
			i := y*s.width + x
			if previous == nil || previous[i] != next[i] {
				if first < 0 {
					first = x
				}
				last = x
			}
		}
		if first < 0 {
			continue
		}
		// Start on a whole character and finish its trailing half.
		for first > 0 && next[y*s.width+first].continuation {
			first--
		}
		for last+1 < s.width && next[y*s.width+last+1].continuation {
			last++
		}
		fmt.Fprintf(&out, "\x1b[%d;%dH", y+1, first+1)
		sgr := ""
		for x := first; x <= last; x++ {
			cell := next[y*s.width+x]
			if cell.continuation {
				continue
			}
			if cell.sgr != sgr {
				out.WriteString(cell.sgr)
				sgr = cell.sgr
			}
			out.WriteString(cell.text)
		}
	}
	if out.Len() == 0 {
		return ""
	}
	return "\x1b[?7l" + out.String() + Reset + "\x1b[?7h"
}
