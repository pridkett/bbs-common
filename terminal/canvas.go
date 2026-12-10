package terminal

import (
	"fmt"
	"strings"

	"github.com/mattn/go-runewidth"
)

// ColorMode describes the color output a screen renderer may use.
type ColorMode uint8

const (
	ColorMono ColorMode = iota
	ColorANSI16
	ColorANSI256
	ColorTrueColor
)

// ColorProfile is deliberately explicit so remote BBS output can stay on its
// negotiated DOS/ANSI palette while a local terminal uses its detected mode.
type ColorProfile struct{ Mode ColorMode }

// DetectColorProfile uses conventional terminal environment hints. Callers
// should pass tty=false for logs or redirected output.
func DetectColorProfile(term, colorTerm string, tty bool) ColorProfile {
	if !tty || strings.EqualFold(term, "dumb") {
		return ColorProfile{Mode: ColorMono}
	}
	colorTerm = strings.ToLower(colorTerm)
	term = strings.ToLower(term)
	if strings.Contains(colorTerm, "truecolor") || strings.Contains(colorTerm, "24bit") || strings.HasSuffix(term, "-direct") || strings.HasSuffix(term, "-truecolor") || term == "xterm-kitty" {
		return ColorProfile{Mode: ColorTrueColor}
	}
	if strings.Contains(term, "256color") {
		return ColorProfile{Mode: ColorANSI256}
	}
	return ColorProfile{Mode: ColorANSI16}
}

// Color is an RGB color. Unset colors inherit the canvas's base color.
type RGBColor struct {
	R, G, B uint8
	Set     bool
}

func RGB(r, g, b uint8) RGBColor { return RGBColor{R: r, G: g, B: b, Set: true} }

// Style is the small set of attributes shared by fixed screens and lightbars.
type Style struct {
	Foreground RGBColor
	Background RGBColor
	Bold       bool
	Underline  bool
	Inverse    bool
}

type Rect struct{ X, Y, Width, Height int }

type Cell struct {
	Text         string
	Style        Style
	Continuation bool
}

type Canvas struct {
	Width, Height int
	Profile       ColorProfile
	Base          Style
	cells         []Cell
}

func NewCanvas(width, height int, profile ColorProfile, base Style) (*Canvas, error) {
	if width < 1 || width > 240 || height < 1 || height > 100 {
		return nil, fmt.Errorf("screen canvas dimensions must be 1–240 columns by 1–100 rows")
	}
	c := &Canvas{Width: width, Height: height, Profile: profile, Base: base, cells: make([]Cell, width*height)}
	c.Fill(Rect{Width: width, Height: height}, base)
	return c, nil
}

func (c *Canvas) index(x, y int) int { return y*c.Width + x }

func (c *Canvas) validRect(r Rect) bool {
	return r.X >= 0 && r.Y >= 0 && r.Width >= 0 && r.Height >= 0 && r.X+r.Width <= c.Width && r.Y+r.Height <= c.Height
}

func (c *Canvas) Fill(rect Rect, style Style) {
	if !c.validRect(rect) {
		return
	}
	for y := rect.Y; y < rect.Y+rect.Height; y++ {
		for x := rect.X; x < rect.X+rect.Width; x++ {
			c.cells[c.index(x, y)] = Cell{Text: " ", Style: style}
		}
	}
}

// Text writes clipped, control-free text in terminal-cell coordinates.
func (c *Canvas) Text(x, y int, text string, style Style) {
	if y < 0 || y >= c.Height || x >= c.Width {
		return
	}
	text = Plain(text)
	for _, r := range text {
		if x < 0 {
			x += max(1, runewidth.RuneWidth(r))
			continue
		}
		width := runewidth.RuneWidth(r)
		if width == 0 {
			if x > 0 {
				idx := c.index(x-1, y)
				if !c.cells[idx].Continuation {
					c.cells[idx].Text += string(r)
				}
			}
			continue
		}
		if x+width > c.Width {
			break
		}
		c.cells[c.index(x, y)] = Cell{Text: string(r), Style: style}
		if width == 2 {
			c.cells[c.index(x+1, y)] = Cell{Style: style, Continuation: true}
		}
		x += width
	}
}

type PanelTheme struct {
	Frame      Style
	Shadow     Style
	Title      Style
	DoubleLine bool
}

// Panel draws a beveled frame and an optional centered title.
func (c *Canvas) Panel(rect Rect, title string, theme PanelTheme) error {
	if rect.Width < 2 || rect.Height < 2 || !c.validRect(rect) {
		return fmt.Errorf("panel rectangle is outside the canvas")
	}
	topLeft, topRight, bottomLeft, bottomRight := "┌", "┐", "└", "┘"
	horizontal, vertical := "─", "│"
	if theme.DoubleLine {
		topLeft, topRight, bottomLeft, bottomRight = "╔", "╗", "╚", "╝"
		horizontal, vertical = "═", "║"
	}
	c.Text(rect.X, rect.Y, topLeft+strings.Repeat(horizontal, rect.Width-2)+topRight, theme.Frame)
	for y := rect.Y + 1; y < rect.Y+rect.Height-1; y++ {
		c.Text(rect.X, y, vertical, theme.Frame)
		c.Text(rect.X+rect.Width-1, y, vertical, theme.Shadow)
	}
	c.Text(rect.X, rect.Y+rect.Height-1, bottomLeft+strings.Repeat(horizontal, rect.Width-2)+bottomRight, theme.Shadow)
	if title != "" {
		label := " " + Plain(title) + " "
		labelWidth := runewidth.StringWidth(label)
		if labelWidth > rect.Width-2 {
			label = runewidth.Truncate(label, rect.Width-2, "")
			labelWidth = runewidth.StringWidth(label)
		}
		c.Text(rect.X+(rect.Width-labelWidth)/2, rect.Y, label, theme.Title)
	}
	return nil
}

type FieldAlignment uint8

const (
	FieldValueRight FieldAlignment = iota
	FieldValueLeft
)

// Field places a label and value on one row, keeping the value aligned even
// when labels have different lengths. Width includes both ends of the field.
func (c *Canvas) Field(x, y, width int, label, value string, labelStyle, valueStyle Style, alignment FieldAlignment) {
	if width <= 0 || y < 0 || y >= c.Height || x >= c.Width {
		return
	}
	labelWidth := max(0, width-1-runewidth.StringWidth(value))
	labelText := runewidth.Truncate(Plain(label), labelWidth, "")
	valueText := runewidth.Truncate(Plain(value), max(0, width-runewidth.StringWidth(labelText)-1), "")
	c.Text(x, y, labelText, labelStyle)
	separatorX := x + runewidth.StringWidth(labelText)
	if separatorX < x+width {
		c.Text(separatorX, y, " ", labelStyle)
	}
	valueX := x + width - runewidth.StringWidth(valueText)
	if alignment == FieldValueLeft {
		valueX = separatorX + 1
	}
	c.Text(valueX, y, valueText, valueStyle)
}

// Hotkeys renders bracket-marked letters such as [Q]uit with a separate style.
func (c *Canvas) Hotkeys(x, y int, text string, normal, key Style) {
	runes := []rune(Plain(text))
	for i := 0; i < len(runes); {
		if runes[i] == '[' && i+2 < len(runes) && runes[i+2] == ']' && runes[i+1] != ' ' {
			c.Text(x, y, string(runes[i]), normal)
			x += runewidth.RuneWidth(runes[i])
			c.Text(x, y, string(runes[i+1]), key)
			x += runewidth.RuneWidth(runes[i+1])
			c.Text(x, y, string(runes[i+2]), normal)
			x += runewidth.RuneWidth(runes[i+2])
			i += 3
			continue
		}
		c.Text(x, y, string(runes[i]), normal)
		x += max(1, runewidth.RuneWidth(runes[i]))
		i++
	}
}

type LightbarTheme struct {
	Normal      Style
	Selected    Style
	Hotkey      Style
	SelectedKey Style
}

// Lightbar draws one padded choice row. The selected style fills the whole row
// so the highlight remains visible when labels are shorter than the viewport.
// An empty key draws only the marker and label.
func (c *Canvas) Lightbar(x, y, width int, choice Choice, selected bool, theme LightbarTheme) {
	if width <= 0 || y < 0 || y >= c.Height || x >= c.Width {
		return
	}
	width = min(width, c.Width-max(0, x))
	normal, keyStyle := theme.Normal, theme.Hotkey
	marker := "  "
	if selected {
		normal, keyStyle, marker = theme.Selected, theme.SelectedKey, "> "
	}
	c.Fill(Rect{X: x, Y: y, Width: width, Height: 1}, normal)
	c.Text(x, y, marker, normal)
	x += runewidth.StringWidth(marker)
	if choice.Key != "" {
		c.Text(x, y, "[", normal)
		c.Text(x+1, y, choice.Key, keyStyle)
		x += runewidth.StringWidth(choice.Key) + 1
		c.Text(x, y, "] ", normal)
		x += 2
	}
	c.Text(x, y, Plain(choice.Label), normal)
}

func (c *Canvas) Render() string {
	var b strings.Builder
	for y := 0; y < c.Height; y++ {
		var current Style
		styleSet := false
		for x := 0; x < c.Width; x++ {
			cell := c.cells[c.index(x, y)]
			if cell.Continuation {
				continue
			}
			if !styleSet || cell.Style != current {
				b.WriteString(cell.Style.SGR(c.Profile))
				current = cell.Style
				styleSet = true
			}
			if cell.Text == "" {
				b.WriteByte(' ')
			} else {
				b.WriteString(cell.Text)
			}
		}
		if styleSet {
			b.WriteString(Reset)
		}
		if y+1 < c.Height {
			b.WriteString("\r\n")
		}
	}
	return b.String()
}

func (s Style) SGR(profile ColorProfile) string {
	if profile.Mode == ColorMono {
		return ""
	}
	params := []string{"0"}
	if s.Foreground.Set {
		params = append(params, colorSGR(s.Foreground, profile, false)...)
	}
	if s.Background.Set {
		params = append(params, colorSGR(s.Background, profile, true)...)
	}
	if s.Bold {
		params = append(params, "1")
	}
	if s.Underline {
		params = append(params, "4")
	}
	if s.Inverse {
		params = append(params, "7")
	}
	if len(params) == 1 {
		return Reset
	}
	return "\x1b[" + strings.Join(params, ";") + "m"
}

func colorSGR(color RGBColor, profile ColorProfile, background bool) []string {
	switch profile.Mode {
	case ColorTrueColor:
		channel := 38
		if background {
			channel = 48
		}
		return []string{fmt.Sprint(channel), "2", fmt.Sprint(color.R), fmt.Sprint(color.G), fmt.Sprint(color.B)}
	case ColorANSI256:
		channel := 38
		if background {
			channel = 48
		}
		return []string{fmt.Sprint(channel), "5", fmt.Sprint(ansi256Index(color))}
	default:
		index := nearestANSI16(color)
		code := 30 + index
		if index >= 8 {
			code = 90 + index - 8
		}
		if background {
			if index >= 8 {
				code = 100 + index - 8
			} else {
				code = 40 + index
			}
		}
		return []string{fmt.Sprint(code)}
	}
}

var ansi16RGB = [16]RGBColor{
	RGB(0, 0, 0), RGB(170, 0, 0), RGB(0, 170, 0), RGB(170, 85, 0),
	RGB(0, 0, 170), RGB(170, 0, 170), RGB(0, 170, 170), RGB(170, 170, 170),
	RGB(85, 85, 85), RGB(255, 85, 85), RGB(85, 255, 85), RGB(255, 255, 85),
	RGB(85, 85, 255), RGB(255, 85, 255), RGB(85, 255, 255), RGB(255, 255, 255),
}

func nearestANSI16(color RGBColor) int {
	best, distance := 0, int64(^uint64(0)>>1)
	for i, candidate := range ansi16RGB {
		d := colorDistance(color, candidate)
		if d < distance {
			best, distance = i, d
		}
	}
	return best
}

func ansi256Index(color RGBColor) int {
	levels := [...]int{0, 95, 135, 175, 215, 255}
	nearest := func(v uint8) int {
		best, distance := 0, 1000
		for i, level := range levels {
			d := int(v) - level
			if d < 0 {
				d = -d
			}
			if d < distance {
				best, distance = i, d
			}
		}
		return best
	}
	red, green, blue := nearest(color.R), nearest(color.G), nearest(color.B)
	cubeIndex := 16 + 36*red + 6*green + blue
	gray := (int(color.R) + int(color.G) + int(color.B)) / 3
	grayIndex := 232 + max(0, min(23, (gray-8+5)/10))
	cubeColor := RGB(uint8(levels[red]), uint8(levels[green]), uint8(levels[blue]))
	grayLevel := uint8(8 + (grayIndex-232)*10)
	grayColor := RGB(grayLevel, grayLevel, grayLevel)
	if colorDistance(color, grayColor) < colorDistance(color, cubeColor) {
		return grayIndex
	}
	return cubeIndex
}

func colorDistance(a, b RGBColor) int64 {
	dr, dg, db := int64(a.R)-int64(b.R), int64(a.G)-int64(b.G), int64(a.B)-int64(b.B)
	return dr*dr + dg*dg + db*db
}
