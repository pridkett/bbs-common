package theme

import (
	"fmt"
	"strings"

	"github.com/mattn/go-runewidth"
	"github.com/pridkett/bbs-common/kitty"
	"github.com/pridkett/bbs-common/terminal"
	"github.com/pridkett/bbs-common/wrap"
)

// Render returns positioned, clipped text for a page after placement.
func (sc Sidecar) Render(place Placement, data Text) string { return renderRegions(sc, place, 0, data) }

// Backdrop describes a placement below non-default cell backgrounds.
func (p Placement) Backdrop(id, placementID uint32) kitty.Placement {
	return kitty.Placement{ImageID: id, PlacementID: placementID, Row: p.Row, Col: p.Column, Rows: p.Rows, Cols: p.Cols, Z: kitty.ZUnderBackgrounds - 1}
}

// Apply configures a menu during SelectionOptions.Reflow. It draws only
// caller-supplied choices. A false return leaves the original selector intact.
// Use a per-connection bank for the current buffer and a fresh bank when
// entering the alternate screen. Clear placements when the selector closes.
func (screen Screen) Apply(profile terminal.Profile, options *terminal.SelectionOptions, bank *kitty.Bank) bool {
	place, ok := screen.Sidecar.Place(profile.Cols, profile.Rows)
	if !ok {
		return false
	}
	if _, ok := screen.Sidecar.Region("list"); !ok {
		return false
	}
	id, upload := bank.Ensure(screen.Image)
	backdrop := place.Backdrop(id, 1)
	options.HeaderImage, options.Focus = nil, nil
	options.Underlay = upload + backdrop.String()
	if hotspots, labels, ok := screen.Hotspots(place, profile, options.Choices); ok {
		options.Artwork = themeText(screen.Sidecar, place, 0, options) + labels
		options.Hotspots, options.Layout = hotspots, nil
		if len(screen.Focus) > 0 {
			options.Focus = themeFocus(bank, screen, backdrop)
		}
	} else {
		layoutThemeList(screen.Sidecar, place, profile, options)
	}
	return true
}

// Text carries live display data. Only display data crosses the theme boundary. A theme cannot look up
// account fields, interpolate escape sequences or dispatch commands.
type Text struct {
	Title, Subtitle, Detail, Prompt, Body string
}

func renderRegions(sc Sidecar, place Placement, shift int, data Text) string {
	var out strings.Builder
	list, hasList := sc.Region("list")
	for _, r := range sc.Regions {
		if r.Kind != "text" {
			continue
		}
		value := r.Literal
		switch r.Source {
		case "title":
			value = data.Title
		case "subtitle":
			value = data.Subtitle
		case "detail":
			value = data.Detail
		case "prompt":
			value = data.Prompt
		case "body":
			value = data.Body
		}
		if value == "" {
			continue
		}
		b := place.Map(r.Bounds)
		if hasList && b.Column == place.Map(list.Bounds).Column && shift > 0 && shift < b.Width {
			b.Column += shift
			b.Width -= shift
		}
		lines := strings.Split(value, "\n")
		for i := range lines {
			lines[i] = terminal.Plain(lines[i])
		}
		if b.Height > 1 && r.Bounds.Height > 1 {
			lines = wrap.Text(strings.Join(lines, "\n"), b.Width)
		}
		for i, line := range lines[:min(b.Height, len(lines))] {
			if i == b.Height-1 && len(lines) > b.Height {
				line = runewidth.Truncate(line, b.Width-1, "") + "…"
			}
			line = runewidth.Truncate(line, b.Width, "…")
			col := b.Column
			free := b.Width - runewidth.StringWidth(line)
			switch r.Align {
			case "center":
				col += free / 2
			case "right":
				col += free
			}
			fmt.Fprintf(&out, "\x1b[%d;%dH%s%s", b.Row+i, col, rgbSGR(themeColor(r.Color)), line)
		}
	}
	out.WriteString(terminal.Reset)
	return out.String()
}

// A hotspot strip may reach the bottom of the artwork. When the buttons
// cannot fit, the paged lightbar also needs two footer rows and a margin.
func layoutThemeList(sc Sidecar, place Placement, profile terminal.Profile, options *terminal.SelectionOptions) {
	list, _ := sc.Region("list")
	bounds := place.Map(list.Bounds)
	bounds.Column = min(bounds.Column, profile.Cols-12)
	bounds.Width = min(max(12, bounds.Width), profile.Cols-bounds.Column)
	bounds.Row = min(bounds.Row, profile.Rows-3)
	bounds.Height = min(bounds.Height, profile.Rows-bounds.Row-2)
	columns := min(max(1, list.Columns), (bounds.Width+2)/14)
	b, columns := fitList(bounds, columns, options.Choices)
	// Text that lines up with the list's left edge moves with it.
	shift := b.Column - place.Map(list.Bounds).Column
	options.Artwork = themeText(sc, place, shift, options)
	options.Hotspots = nil
	options.Layout = &terminal.SelectionLayout{Row: b.Row, Column: b.Column, Width: b.Width, Height: b.Height,
		Columns: columns, ScreenCols: profile.Cols, ScreenRows: profile.Rows}
}

// themeFocus lights the focused hotspot with its focus art: the art covers
// the same cells as the backdrop, so the lit button lands on the one in the
// backdrop at any size. Each move removes the previous art; images upload
// once per connection.
func themeFocus(bank *kitty.Bank, screen Screen, backdrop kitty.Placement) func(string) string {
	art := map[string][]byte{}
	for _, r := range screen.Sidecar.Regions {
		if a, ok := screen.Focus[r.ID]; ok {
			art[r.Command] = a
		}
	}
	var lit kitty.Placement
	return func(key string) string {
		var out strings.Builder
		if lit.ImageID != 0 {
			out.WriteString(lit.Remove())
			lit = kitty.Placement{}
		}
		a, ok := art[menuShortcut(key)]
		if !ok {
			return out.String()
		}
		id, upload := bank.Ensure(a)
		out.WriteString(upload)
		lit = backdrop
		lit.ImageID, lit.PlacementID, lit.Z = id, backdrop.PlacementID+1, kitty.ZUnderBackgrounds
		out.WriteString(lit.String())
		return out.String()
	}
}

// themeText writes the text regions over the backdrop.
func themeText(sc Sidecar, place Placement, shift int, o *terminal.SelectionOptions) string {
	return renderRegions(sc, place, shift, Text{Title: o.Title, Subtitle: o.Subtitle, Detail: o.Detail, Prompt: o.Prompt})
}

func themeColor(name string) [3]uint8 {
	if c, ok := Colors[name]; ok {
		return c
	}
	return Colors["chrome"]
}

func rgbSGR(c [3]uint8) string { return fmt.Sprintf("\x1b[0;38;2;%d;%d;%dm", c[0], c[1], c[2]) }

// Hotspots turns a screen's hotspot regions into clickable areas for
// the choices they name, and lays every other choice into one-row areas of
// the list region, so focus, arrows and the mouse move across both. A
// hotspot with focus art highlights only its label's text. It
// reports false when the screen has no hotspots or the remaining choices do
// not fit the list region; the caller then uses the plain list layout.
func (screen Screen) Hotspots(place Placement, profile terminal.Profile, choices []terminal.Choice) (*terminal.HotspotMap, string, bool) {
	sc := screen.Sidecar
	regions := map[string]Region{}
	for _, r := range sc.Regions {
		if r.Kind == "hotspot" {
			regions[r.Command] = r
		}
	}
	if len(regions) == 0 {
		return nil, "", false
	}
	list, _ := sc.Region("list")
	lb := place.Map(list.Bounds)
	columns := max(1, list.Columns)
	slotWidth := (lb.Width - 2*(columns-1)) / columns
	var leftover []terminal.Choice
	for _, c := range choices {
		if _, ok := regions[menuShortcut(c.Key)]; !ok {
			leftover = append(leftover, c)
		}
	}
	if len(leftover) > columns*lb.Height || slotWidth < 8 || lb.Row+lb.Height-1 >= profile.Rows {
		return nil, "", false
	}
	m := &terminal.HotspotMap{Version: 1}
	m.Screen.Columns, m.Screen.Rows = profile.Cols, profile.Rows
	var labels strings.Builder
	label := func(c terminal.Choice, b Bounds, center bool) {
		text := runewidth.Truncate("["+c.Key+"] "+terminal.Plain(c.Label), b.Width, "…")
		col := b.Column
		if center {
			col += (b.Width - runewidth.StringWidth(text)) / 2
		}
		key := "[" + c.Key + "]"
		fmt.Fprintf(&labels, "\x1b[%d;%dH%s%s%s", b.Row, col, rgbSGR(Colors["phosphor"]), key, rgbSGR(Colors["chrome"]))
		labels.WriteString(strings.TrimPrefix(text, key))
	}
	add := func(id string, c terminal.Choice, hit, highlight Bounds) {
		h := terminal.Hotspot{ID: id, Label: runewidth.Truncate(terminal.Plain(c.Label), 80, ""), Command: c.Key,
			Bounds: terminal.HotspotBounds{Column: hit.Column, Row: hit.Row, Width: hit.Width, Height: hit.Height}}
		if h.Label == "" {
			h.Label = c.Key
		}
		h.Highlight.Foreground, h.Highlight.Background = "brightWhite", "magenta"
		if _, lit := screen.Focus[id]; lit {
			// The focus art lights the button; a cell bar would cover it.
			h.Highlight.Background = ""
		}
		h.Highlight.Bounds = &terminal.HotspotBounds{Column: highlight.Column, Row: highlight.Row, Width: highlight.Width, Height: highlight.Height}
		m.Hotspots = append(m.Hotspots, h)
	}
	slot := 0
	for _, c := range choices {
		if r, ok := regions[menuShortcut(c.Key)]; ok {
			hit, well := place.Map(r.Bounds), place.Map(*r.Label)
			add(r.ID, c, hit, well)
			label(c, well, true)
			continue
		}
		col, row := slot/lb.Height, slot%lb.Height
		b := Bounds{Column: lb.Column + col*(slotWidth+2), Row: lb.Row + row, Width: slotWidth, Height: 1}
		add(fmt.Sprintf("item-%d", slot), c, b, b)
		label(c, b, false)
		slot++
	}
	if m.Validate() != nil {
		return nil, "", false
	}
	labels.WriteString(terminal.Reset)
	return m, labels.String(), true
}

// menuShortcut spells a selection key as the menu document does.
func menuShortcut(key string) string {
	if key == " " {
		return "SPACE"
	}
	return key
}

// fitList narrows a list region to the columns and width its choices need
// and centers that block in the region, so a list that leaves designed
// columns empty (a large terminal gives each column more rows) sits in the
// middle of its panel instead of hugging the left edge. The lightbar fills
// columns top to bottom, so a column is used only once the ones before it
// are full.
func fitList(b Bounds, columns int, choices []terminal.Choice) (Bounds, int) {
	const minCell, gap, footerWidth = 12, 2, 48
	used := max(1, min(columns, (len(choices)+b.Height-1)/max(1, b.Height)))
	if used == columns {
		// Every designed column is in use: keep the artist's layout.
		return b, columns
	}
	widest := minCell
	for _, c := range choices {
		widest = max(widest, runewidth.StringWidth("> ["+c.Key+"] "+terminal.Plain(c.Label))+1)
	}
	cell := min(widest, (b.Width-gap*(used-1))/used)
	if cell < minCell {
		return b, columns
	}
	// Keep room for the key hints printed under the list.
	width := max(used*cell+gap*(used-1), min(b.Width, footerWidth))
	b.Column += (b.Width - width) / 2
	b.Width = width
	return b, used
}
