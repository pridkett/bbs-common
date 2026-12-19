package terminal

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"

	"github.com/pridkett/bbs-common/kitty"
	"github.com/pridkett/bbs-common/lightbar"
)

// SelectionLayout reserves a rectangle plus two footer/status rows in an ANSI
// screen. Artwork authors must leave those cells available to the selector.
type SelectionLayout struct {
	Row        int `json:"row"`
	Column     int `json:"column"`
	Width      int `json:"width"`
	Height     int `json:"height"`
	Columns    int `json:"columns,omitempty"`
	ScreenCols int `json:"screen_columns,omitempty"`
	ScreenRows int `json:"screen_rows,omitempty"`
}

func (l SelectionLayout) Validate() error {
	if l.Row < 1 || l.Row > 100 || l.Column < 1 || l.Column > 240 || l.Width < 12 || l.Width > 239 || l.Height < 1 || l.Height > 98 || l.Row+l.Height+2 > 100 || l.Column+l.Width > 240 {
		return fmt.Errorf("invalid lightbar overlay bounds")
	}
	if l.Columns < 0 || l.Columns > 4 || l.Width < max(1, l.Columns)*12+max(0, l.Columns-1)*2 {
		return fmt.Errorf("invalid lightbar columns")
	}
	if l.ScreenCols != 0 || l.ScreenRows != 0 {
		if _, err := NewProfile(l.ScreenCols, l.ScreenRows); err != nil || l.Column+l.Width > l.ScreenCols || l.Row+l.Height+2 > l.ScreenRows {
			return fmt.Errorf("invalid lightbar artwork screen bounds")
		}
	}
	return nil
}

type Choice struct{ Key, Label string }

// ChoiceDecoration adds a visual section break or a row theme without
// occupying a selectable position.
type ChoiceDecoration struct {
	Section *string
	Theme   *LightbarTheme
}

// SelectionImage places a Kitty image over authored ANSI artwork. Row and
// Column are one-based terminal coordinates, as in SelectionLayout.
type SelectionImage struct {
	Image       *KittyImage
	Row, Column int
}

// SelectionRaster places an opaque, mutable chart or panel over ANSI artwork.
// Bounds uses zero-based terminal cells, like the canvas drawing methods.
type SelectionRaster struct {
	Image  *image.NRGBA
	Bounds Rect
}

type SelectionOptions struct {
	Title, Detail, Prompt string
	Subtitle, ThirdTitle  string
	Theme                 *LightbarTheme
	Choices               []Choice
	Decorations           map[string]ChoiceDecoration
	Hints                 map[string]string // Optional help for the highlighted shortcut.
	Keys, Initial         string
	Shortcuts             []string
	Immediate             bool
	AtRoot                bool
	PreserveScrollback    bool // Draw in the alternate buffer and restore the caller’s main screen.
	Artwork               string
	HeaderImage           func() (*KittyImage, error)    // Optional image for generated headings.
	ArtworkImage          func() (SelectionImage, error) // Optional image, resolved after each full artwork redraw.
	Raster                func(Profile) (SelectionRaster, error)
	// InPlace handles a choice without leaving the screen and refreshes Raster.
	InPlace func(key string) (handled bool, err error)
	// Underlay is written after the screen is cleared on every full redraw,
	// before artwork and choices: for example a Kitty image placed under the
	// text. It is never rasterized for hotspot hit testing. With an underlay
	// the screen is cleared with ED 0 rather than ED 2, so terminals keep
	// images uploaded for it (see underlayClear).
	Underlay string
	Layout   *SelectionLayout
	Hotspots *HotspotMap
	Reflow   func(Profile, *SelectionOptions) // Refresh profile-dependent labels or artwork.
	// Sound returns sequences to write for a SoundOpen, SoundMove or SoundError event,
	// such as a terminal audio cue, or "" for none. Sequences it returns must
	// not move the cursor or draw.
	Sound func(event string) string
	// Focus returns sequences to write when key becomes the highlighted
	// choice and again after every full redraw, such as a Kitty placement
	// that lights a graphical button over the Underlay. It is not called
	// without ANSI.
	Focus func(key string) string
}

// Selection events passed to SelectionOptions.Sound.
const (
	SoundOpen  = "open"  // the screen finished its first draw
	SoundMove  = "move"  // the highlight moved to another choice
	SoundError = "error" // an unknown or incomplete command was typed
)

func validShortcut(code string) bool {
	if code == " " {
		return true
	}
	if len(code) > 16 && len(code) <= 19 {
		for _, b := range []byte(code) {
			if b < '0' || b > '9' {
				return false
			}
		}
		return true
	}
	if len(code) < 1 || len(code) > 16 {
		return false
	}
	for _, b := range []byte(code) {
		if b < 33 || b > 126 || b >= 'a' && b <= 'z' {
			return false
		}
	}
	return true
}
func validateShortcuts(codes []string) error {
	if len(codes) < 1 || len(codes) > 201 {
		return fmt.Errorf("need 1–201 shortcut codes")
	}
	seen := map[string]bool{}
	for _, code := range codes {
		if !validShortcut(code) || seen[code] {
			return fmt.Errorf("invalid or duplicate shortcut")
		}
		seen[code] = true
	}
	return nil
}
func shortcutMatch(prefix string, codes []string) (exact, longer bool) {
	return lightbar.Match(prefix, codes)
}

// Shortcut supports the legacy multi-character command concept. An exact
// unambiguous code executes immediately; Enter confirms an ambiguous prefix.
func (c *Console) Shortcut(ctx context.Context, prompt string, codes []string, alerts <-chan Notification) (string, error) {
	if err := validateShortcuts(codes); err != nil {
		return "", err
	}
	return c.input(ctx, prompt, 16, false, alerts, codes, "", false, false)
}

// ShortcutOrEnter keeps immediate command keys while allowing an empty Enter
// to dismiss temporary tutorial help. Other shortcut prompts keep ignoring it.
func (c *Console) ShortcutOrEnter(ctx context.Context, prompt string, codes []string, alerts <-chan Notification) (string, error) {
	if err := validateShortcuts(codes); err != nil {
		return "", err
	}
	return c.input(ctx, prompt, 16, false, alerts, codes, "", false, true)
}

type SelectionResult struct{ Key, Selected string }

func validHotkeys(keys string) bool {
	if len(keys) == 0 || len(keys) > 128 {
		return false
	}
	seen := map[byte]bool{}
	for _, b := range []byte(keys) {
		if b < 33 || b > 126 || b >= 'a' && b <= 'z' || seen[b] {
			return false
		}
		seen[b] = true
	}
	return true
}

// Select owns the terminal while an ANSI lightbar is active. The result keeps
// the highlighted key even on Escape so each caller can resume its own stack.
// underlayClear resets attributes, homes the cursor and erases to the end of
// the screen without the image deletion a full clear causes.
const underlayClear = "\x1b[0m\x1b[H\x1b[J"

func (c *Console) Select(ctx context.Context, o SelectionOptions, alerts <-chan Notification) (result SelectionResult, err error) {
	c.refreshProfile()
	if _, err = NewProfile(c.Profile.Cols, c.Profile.Rows); err != nil {
		return result, err
	}
	if len(o.Choices) == 0 || len(o.Choices) > 200 {
		return result, fmt.Errorf("selector needs 1–200 visible choices")
	}
	seen := map[string]bool{}
	for _, choice := range o.Choices {
		if !validShortcut(choice.Key) || seen[choice.Key] || Plain(choice.Label) != choice.Label {
			return result, fmt.Errorf("invalid selector choice")
		}
		seen[choice.Key] = true
	}
	if len(o.Shortcuts) == 0 && o.Keys == "" {
		for _, choice := range o.Choices {
			o.Shortcuts = append(o.Shortcuts, choice.Key)
		}
	}
	if o.Keys != "" {
		if !validHotkeys(o.Keys) || len(o.Shortcuts) > 0 {
			return result, fmt.Errorf("invalid selector shortcut keys")
		}
		for _, b := range []byte(o.Keys) {
			o.Shortcuts = append(o.Shortcuts, string(b))
		}
	}
	if err = validateShortcuts(o.Shortcuts); err != nil {
		return result, err
	}
	for _, choice := range o.Choices {
		exact, _ := shortcutMatch(choice.Key, o.Shortcuts)
		if !exact {
			return result, fmt.Errorf("visible choice lacks executable shortcut")
		}
	}
	minimumWidth := 12
	for _, choice := range o.Choices {
		minimumWidth = max(minimumWidth, len(choice.Key)+8)
	}
	source := o
	var layout SelectionLayout
	var columns, cellWidth, pageSize, selected int
	type selectionRow struct {
		choice  int
		section string
	}
	var rows []selectionRow
	var choiceRows []int
	var artworkScreen *ansiScreen
	var compact bool
	var history historyCursor
	pending, status, baseStatus := "", "", ""
	commandFooter := func() string {
		if c.submitted(pending) {
			return "Command [" + pending + "]  Up/Down History  Enter Select  Backspace Edit"
		}
		return "Command [" + pending + "]  Backspace Edit  Enter Select"
	}
	invalidInput := false
	configure := func(focus string) error {
		o = source
		if o.Reflow != nil {
			o.Reflow(c.Profile, &o)
		}
		layout = SelectionLayout{Row: 6, Column: 3, Width: c.Profile.Cols - 4, Height: c.Profile.Rows - 10}
		artworkScreen, compact = nil, false
		compactStatus := "Compact menu: layout does not fit these choices or screen."
		if o.Hotspots != nil {
			if err = o.Hotspots.Validate(); err != nil {
				return err
			}
			if o.Layout != nil {
				return fmt.Errorf("hotspots replace the rectangular selector layout")
			}
			ordered, covered := o.Hotspots.active(o.Choices)
			if covered && o.Hotspots.Screen.Columns <= c.Profile.Cols && o.Hotspots.Screen.Rows <= c.Profile.Rows && o.Artwork != "" {
				artworkScreen, _ = rasterizeANSI(o.Artwork, o.Hotspots.Screen.Columns, o.Hotspots.Screen.Rows)
			}
			if artworkScreen == nil {
				compact, o.Artwork, o.Hotspots = true, "", nil
				compactStatus = "Compact menu: artwork unavailable for these choices or screen."
			} else {
				o.Choices = ordered
			}
		}
		if o.Layout != nil {
			if err = o.Layout.Validate(); err != nil {
				return err
			}
			if o.Artwork != "" && (o.Layout.ScreenCols == 0 || o.Layout.ScreenRows == 0) {
				return fmt.Errorf("selector artwork needs declared screen bounds")
			}
			if max(o.Layout.Row+o.Layout.Height+2, o.Layout.ScreenRows) <= c.Profile.Rows && max(o.Layout.Column+o.Layout.Width, o.Layout.ScreenCols) <= c.Profile.Cols && (o.Layout.Width-2*(max(1, o.Layout.Columns)-1))/max(1, o.Layout.Columns) >= minimumWidth {
				layout = *o.Layout
			} else {
				compact = true
				o.Artwork = ""
			}
		} else if o.Artwork != "" && artworkScreen == nil {
			return fmt.Errorf("selector artwork needs explicit overlay bounds")
		}
		columns = max(1, layout.Columns)
		cellWidth = (layout.Width - 2*(columns-1)) / columns
		pageSize = layout.Height * columns
		rows = rows[:0]
		choiceRows = choiceRows[:0]
		selected = 0
		for i, choice := range o.Choices {
			if section := o.Decorations[choice.Key].Section; section != nil && columns == 1 && pageSize > 1 && o.Hotspots == nil {
				// Keep a section title with its first choice when the list pages.
				if *section != "" && len(rows)%pageSize == pageSize-1 {
					rows = append(rows, selectionRow{choice: -1})
				}
				rows = append(rows, selectionRow{choice: -1, section: *section})
			}
			choiceRows = append(choiceRows, len(rows))
			rows = append(rows, selectionRow{choice: i})
			if choice.Key == focus {
				selected = i
			}
		}
		keepNotice := status != baseStatus
		baseStatus = o.Prompt
		if compact {
			baseStatus = compactStatus
		}
		if !keepNotice {
			status = baseStatus
		}
		return nil
	}
	// bar is the lightbar over the laid-out rows; section headings cannot
	// hold it.
	bar := func() *lightbar.Bar {
		selectable := make([]bool, len(rows))
		for i, row := range rows {
			selectable[i] = row.choice >= 0
		}
		return &lightbar.Bar{Selectable: selectable, Height: layout.Height, Columns: columns, Wrap: true, Selected: choiceRows[selected]}
	}
	if err = configure(o.Initial); err != nil {
		return result, err
	}
	writeFailed := false
	write := func(text string) error {
		err := c.Write(text)
		if err != nil {
			writeFailed = true
			return fmt.Errorf("%w: %w", ErrOutput, err)
		}
		return err
	}
	cue := func(event string) error {
		if o.Sound == nil {
			return nil
		}
		if seq := o.Sound(event); seq != "" {
			return write(seq)
		}
		return nil
	}
	cuedSelection := -1
	focused := "" // the key Focus last ran for; "" after a full redraw
	const enableMouse = "\x1b[?1003h\x1b[?1006h"
	const disableMouse = "\x1b[?1006l\x1b[?1003l"
	var placedArt *KittyImage
	var raster kitty.Frame
	rasterDirty := true
	alternate := o.PreserveScrollback && !c.NoANSI
	defer func() {
		result.Selected = o.Choices[selected].Key
		if !writeFailed {
			err = errors.Join(err, raster.Close(write))
			restore := disableMouse
			if placedArt != nil {
				restore = placedArt.Delete() + restore
			}
			if alternate {
				restore += "\x1b[?1049l"
			}
			err = errors.Join(err, write(restore+Reset+"\x1b[?25h"))
		}
	}()
	if alternate {
		if err = write("\x1b[?1049h"); err != nil {
			return result, err
		}
	}
	// These lines use DOS foreground colors on black. DOS and ANSI index
	// the same palette in different orders (for example, DOS 14 is yellow).
	lineColor := func(dos byte) string {
		if o.Theme != nil {
			switch dos {
			case 7:
				return o.Theme.Normal.SGR(c.canvasColors())
			case 14:
				return o.Theme.Hotkey.SGR(c.canvasColors())
			}
		}
		if !c.TrueColor {
			return Attribute(dos)
		}
		dosToANSI := [...]int{0, 4, 2, 6, 1, 5, 3, 7, 8, 12, 10, 14, 9, 13, 11, 15}
		return Style{Foreground: ansi16RGB[dosToANSI[dos]], Background: ansi16RGB[0]}.SGR(c.canvasColors())
	}
	// Redraws repaint only what changed since the background was drawn, so a
	// lightbar move or mouse hover sends a few cells, not the whole screen.
	painted := map[string]string{}
	var artworkFrame []ansiCell
	paint := func(position, body string) error {
		if previous, ok := painted[position]; ok && previous == body {
			return nil
		}
		if err := write(position + body); err != nil {
			delete(painted, position)
			return err
		}
		painted[position] = body
		return nil
	}
	line := func(row int, text string, attribute byte) error {
		text = runewidth.Truncate(Plain(text), layout.Width, "…")
		text += strings.Repeat(" ", max(0, layout.Width-runewidth.StringWidth(text)))
		return paint(fmt.Sprintf("\x1b[%d;%dH", row, layout.Column), lineColor(attribute)+text+Reset)
	}
	placeArt := func(art *KittyImage, row, col int) error {
		if err := write(art.At(row, col)); err != nil {
			return err
		}
		placedArt = art
		return nil
	}
	drawBackground := func() error {
		clear(painted)
		focused = ""
		artworkFrame = nil
		raster.Invalidate()
		rasterDirty = true
		if placedArt != nil {
			if err := write(placedArt.Delete()); err != nil {
				return err
			}
			placedArt = nil
		}
		clearScreen := Clear
		if artworkScreen == nil && strings.Contains(o.Artwork, "\x1b[2J") {
			clearScreen = "\x1b[H"
		}
		if o.Underlay != "" && !c.NoANSI {
			// A full clear (ED 2) makes Kitty and Ghostty delete every image
			// that is not placed at that moment, including an underlay image
			// uploaded just before. Erasing from home to the end (ED 0)
			// clears the same cells and keeps stored images.
			clearScreen = underlayClear
		}
		if err := write(clearScreen + enableMouse + "\x1b[?25l"); err != nil {
			return err
		}
		if o.Underlay != "" && !c.NoANSI {
			if err := write(o.Underlay); err != nil {
				return err
			}
		}
		if o.Artwork != "" && artworkScreen == nil {
			if err := write(o.Artwork + Reset); err != nil {
				return err
			}
			if o.ArtworkImage != nil && !c.NoANSI {
				p, err := o.ArtworkImage()
				if err != nil {
					return err
				}
				if p.Image != nil && p.Row >= 1 && p.Column >= 1 &&
					p.Row <= c.Profile.Rows-imageRows(p.Image)+1 && p.Column <= c.Profile.Cols-imageCols(p.Image)+1 {
					return placeArt(p.Image, p.Row, p.Column)
				}
			}
		} else if artworkScreen == nil {
			lines := []string{o.Title}
			for _, title := range []string{o.Subtitle, o.ThirdTitle} {
				if title != "" {
					lines = append(lines, title)
				}
			}
			lines = append(lines, o.Detail)
			headerWidth := c.Profile.Cols - 4
			var art *KittyImage
			if o.HeaderImage != nil && !c.NoANSI {
				var imageErr error
				art, imageErr = o.HeaderImage()
				if imageErr != nil {
					return imageErr
				}
			}
			artCol := 0
			if art != nil && 2+imageRows(art) <= layout.Row {
				artCol = c.Profile.Cols - imageCols(art) - 1
				if artCol > 20 {
					headerWidth = artCol - 4
				}
			}
			for i, text := range lines {
				color := 7
				if i == 0 {
					color = 11
				}
				titleColor := lineColor(byte(color))
				if err := write(fmt.Sprintf("\x1b[%d;3H", 2+i) + titleColor + runewidth.Truncate(Plain(text), headerWidth, "…") + Reset); err != nil {
					return err
				}
			}
			if artCol > 20 {
				return placeArt(art, 2, artCol)
			}
		}
		return nil
	}
	if err = drawBackground(); err != nil {
		return result, err
	}
	redraw := func() error {
		if selected != cuedSelection {
			if cuedSelection >= 0 {
				if err := cue(SoundMove); err != nil {
					return err
				}
			}
			cuedSelection = selected
		}
		if key := o.Choices[selected].Key; o.Focus != nil && !c.NoANSI && key != focused {
			if seq := o.Focus(key); seq != "" {
				if err := write(seq); err != nil {
					return err
				}
			}
			focused = key
		}
		if rasterDirty {
			rasterDirty = false
			art := SelectionRaster{}
			if o.Raster != nil && !compact && !c.NoANSI {
				var err error
				art, err = o.Raster(c.Profile)
				if err != nil {
					return err
				}
			}
			r := art.Bounds
			cells := image.Rectangle{Min: image.Pt(r.X+1, r.Y+1), Max: image.Pt(r.X+r.Width+1, r.Y+r.Height+1)}
			where, fits := c.Profile.KittyViewport().FramePlacement(cells, kitty.ZOverText)
			if art.Image == nil || !fits {
				if err := raster.Close(write); err != nil {
					return err
				}
			} else {
				if _, err := raster.Present(art.Image, where, nil, write); err != nil {
					return err
				}
			}
		}
		if artworkScreen != nil {
			h := o.Hotspots.hotspot(o.Choices[selected].Key)
			frame := artworkScreen.frame(h)
			if changes := artworkScreen.renderChanges(artworkFrame, frame); changes != "" {
				if err := write(changes); err != nil {
					artworkFrame = nil
					return err
				}
				clear(painted) // The footer row may have been repainted.
			}
			artworkFrame = frame
			footer := "Tab/Arrows Move  Click/Enter Select  Esc Back | " + h.Label
			if o.AtRoot {
				footer = "Tab/Arrows Move  Click/Enter Select  Esc Redraw | " + h.Label
			}
			if pending != "" {
				footer = commandFooter()
			}
			if status != "" {
				footer = status + " | " + footer
			}
			text := runewidth.Truncate(Plain(footer), o.Hotspots.Screen.Columns-1, "…")
			text += strings.Repeat(" ", max(0, o.Hotspots.Screen.Columns-1-runewidth.StringWidth(text)))
			return paint(fmt.Sprintf("\x1b[%d;1H", o.Hotspots.Screen.Rows), lineColor(7)+text+Reset)
		}
		top := choiceRows[selected] / pageSize * pageSize
		normalStyle := Style{Foreground: ansi16RGB[7], Background: ansi16RGB[0]}
		selectedStyle := Style{Foreground: ansi16RGB[0], Background: ansi16RGB[14]}
		theme := LightbarTheme{
			Normal: normalStyle, Selected: selectedStyle,
			Hotkey:      Style{Foreground: ansi16RGB[14], Background: ansi16RGB[0]},
			SelectedKey: Style{Foreground: ansi16RGB[0], Background: ansi16RGB[14], Bold: true},
		}
		if o.Theme != nil {
			theme = *o.Theme
		}
		for column := 0; column < columns; column++ {
			for row := 0; row < layout.Height; row++ {
				i := top + column*layout.Height + row
				rowCanvas, canvasErr := NewCanvas(cellWidth, 1, c.canvasColors(), theme.Normal)
				if canvasErr != nil {
					return canvasErr
				}
				if i < len(rows) {
					entry := rows[i]
					if entry.choice >= 0 {
						choice := o.Choices[entry.choice]
						rowTheme := theme
						if decorated := o.Decorations[choice.Key].Theme; decorated != nil {
							rowTheme = *decorated
						}
						rowCanvas.Lightbar(0, 0, cellWidth, choice, entry.choice == selected, rowTheme)
					} else if entry.section != "" {
						heading := theme.Hotkey
						heading.Bold = true
						rowCanvas.Text(2, 0, runewidth.Truncate(Plain(entry.section), cellWidth-2, "…"), heading)
					}
				}
				if err := paint(fmt.Sprintf("\x1b[%d;%dH", layout.Row+row, layout.Column+column*(cellWidth+2)), rowCanvas.Render()+Reset); err != nil {
					return err
				}
			}
		}
		footer := "Arrows Move  Enter Select  Esc Back"
		if o.AtRoot {
			footer = "Arrows Move  Enter Select  Esc Redraw"
		}
		if o.Immediate && len(footer)+len("Letter Run  ") <= layout.Width {
			footer = strings.Replace(footer, "Enter Select", "Letter Run  Enter Select", 1)
		}
		if pending != "" {
			footer = commandFooter()
		}
		pages := (len(rows) + pageSize - 1) / pageSize
		if pages > 1 {
			footer += fmt.Sprintf("  %d/%d", choiceRows[selected]/pageSize+1, pages)
		}
		if err := line(layout.Row+layout.Height+1, footer, 7); err != nil {
			return err
		}
		hint := status
		if help := o.Hints[o.Choices[selected].Key]; help != "" && pending == "" && status == baseStatus && !compact {
			hint = help
		}
		return line(layout.Row+layout.Height+2, hint, 14)
	}
	if err = redraw(); err != nil {
		return result, err
	}
	if err = cue(SoundOpen); err != nil {
		return result, err
	}
	activate := func(key string) (bool, error) {
		if o.InPlace == nil {
			return false, nil
		}
		handled, err := o.InPlace(key)
		if err != nil || !handled {
			return handled, err
		}
		pending, status = "", baseStatus
		rasterDirty = true
		return true, redraw()
	}
	reflow := func() (bool, error) {
		if !c.refreshProfile() {
			return false, nil
		}
		if err := configure(o.Choices[selected].Key); err != nil {
			return true, err
		}
		if err := drawBackground(); err != nil {
			return true, err
		}
		return true, redraw()
	}
	read := func(readctx context.Context, notify bool) (byte, error) {
		if err := readctx.Err(); err != nil {
			return 0, err
		}
		if len(c.pending) > 0 {
			b := c.pending[0]
			c.pending = c.pending[1:]
			return b, nil
		}
		for {
			a, resized := alerts, c.Resize.Changes
			if !notify {
				a, resized = nil, nil
			} else if _, err := reflow(); err != nil {
				return 0, err
			}
			select {
			case <-readctx.Done():
				return 0, readctx.Err()
			case <-resized:
				continue
			case msg, ok := <-a:
				if !ok {
					alerts = nil
					continue
				}
				text := msg.Text()
				if text == "" {
					continue
				}
				status = Plain(text)
				if err := redraw(); err != nil {
					return 0, err
				}
			case b, ok := <-c.In:
				if !ok {
					return 0, io.EOF
				}
				return b, nil
			}
		}
	}
	for {
		b, e := read(ctx, true)
		if e != nil {
			return result, e
		}
		if c.skipLF {
			c.skipLF = false
			if b == '\n' {
				continue
			}
		}
		move := ""
		switch b {
		case 3:
			return result, ErrInterrupted
		case 4:
			return result, io.EOF
		case 12:
			if err = drawBackground(); err != nil {
				return result, err
			}
			if err = redraw(); err != nil {
				return result, err
			}
			continue
		case '\r', '\n':
			c.skipLF = b == '\r'
			if pending == "" && invalidInput {
				status = "Unknown shortcut. Use arrows or type a valid command."
				if err = cue(SoundError); err != nil {
					return result, err
				}
				if err = redraw(); err != nil {
					return result, err
				}
				continue
			}
			c.rememberCommand(pending)
			history = historyCursor{}
			key := pending
			if key == "" {
				key = o.Choices[selected].Key
			}
			if exact, _ := shortcutMatch(key, o.Shortcuts); !exact {
				status = "Complete the command, or use arrows to select."
				if c.submitted(pending) {
					status = "Unknown command: " + pending
					pending = ""
				}
				if err = cue(SoundError); err != nil {
					return result, err
				}
				if err = redraw(); err != nil {
					return result, err
				}
				continue
			}
			if handled, err := activate(key); err != nil {
				return result, err
			} else if handled {
				continue
			}
			return SelectionResult{Key: key}, nil
		case 8, 127:
			history = historyCursor{}
			invalidInput = false
			if len(pending) > 0 {
				pending = pending[:len(pending)-1]
			}
		case '\t':
			move = "next"
		case 27:
			esc, cancel := context.WithTimeout(ctx, 70*time.Millisecond)
			next, e := read(esc, false)
			if e != nil {
				cancel()
				if ctx.Err() != nil {
					return result, ctx.Err()
				}
				return result, ErrCancelled
			}
			if next != '[' && next != 'O' {
				c.pending = append([]byte{next}, c.pending...)
				cancel()
				return result, ErrCancelled
			}
			seq := []byte{next}
			for len(seq) <= 64 {
				next, e = read(esc, false)
				if e != nil {
					break
				}
				seq = append(seq, next)
				if next >= 0x40 && next <= 0x7e {
					break
				}
			}
			cancel()
			if len(seq) > 64 {
				return result, errors.Join(ErrInputLimit, ErrControlSequence)
			}
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			if e != nil {
				if errors.Is(e, io.EOF) {
					return result, e
				}
				continue
			}
			if mouse, ok := ParseSGRMouse(seq); ok {
				if changed, err := reflow(); changed || err != nil {
					if err != nil {
						return result, err
					}
					continue
				}
				if o.Hotspots != nil {
					index := o.Hotspots.hit(mouse.Column, mouse.Row, o.Choices)
					if index >= 0 {
						if mouse.Motion {
							invalidInput = false
						}
						if mouse.Motion && selected != index {
							selected, pending, status = index, "", baseStatus
							if err = redraw(); err != nil {
								return result, err
							}
						} else if !mouse.Motion && mouse.Pressed && mouse.Button == 0 {
							selected = index
							key := o.Choices[selected].Key
							if handled, err := activate(key); err != nil {
								return result, err
							} else if handled {
								continue
							}
							return SelectionResult{Key: key}, nil
						}
					}
					continue
				}
				// Hovering a visible choice moves the lightbar; a plain left
				// press activates it. Reports elsewhere do not affect selection.
				if mouse.Column < layout.Column+layout.Width {
					i := bar().At(lightbar.Geometry{Column: layout.Column, Row: layout.Row, CellWidth: cellWidth, Gap: 2}, -1, mouse.Column, mouse.Row)
					if i >= 0 {
						index := rows[i].choice
						if mouse.Motion {
							invalidInput = false
						}
						if mouse.Motion {
							if index != selected {
								selected = index
								pending = ""
								status = baseStatus
								if err = redraw(); err != nil {
									return result, err
								}
							}
							continue
						}
						if mouse.Pressed && mouse.Button == 0 {
							selected = index
							key := o.Choices[selected].Key
							if handled, err := activate(key); err != nil {
								return result, err
							} else if handled {
								continue
							}
							return SelectionResult{Key: key}, nil
						}
					}
				}
				continue
			}
			if command, ok := c.recallCommand(&history, pending, string(seq)); ok {
				pending = command
				break
			}
			switch string(seq) {
			case "[Z":
				move = "previous"
			case "[A", "OA":
				move = "up"
			case "[B", "OB":
				move = "down"
			case "[C", "OC":
				if o.Hotspots != nil || columns > 1 {
					move = "right"
				} else {
					continue
				}
			case "[D", "OD":
				if o.Hotspots != nil || columns > 1 {
					move = "left"
				} else {
					continue
				}
			case "[H", "OH", "[1~", "[7~":
				move = "home"
			case "[F", "OF", "[4~", "[8~":
				move = "end"
			case "[5~":
				move = "pageup"
			case "[6~":
				move = "pagedown"
			default:
				continue
			}
		default:
			if b >= 'a' && b <= 'z' {
				b -= 32
			}
			spaceShortcut, _ := shortcutMatch(" ", o.Shortcuts)
			if b < 33 && !(b == ' ' && spaceShortcut) || b > 126 {
				continue
			}
			key := pending + string(b)
			exact, longer := shortcutMatch(key, o.Shortcuts)
			immediate := o.Immediate && c.immediateShortcut(key, exact, longer)
			if c.submitted(key) && !immediate {
				if len(key) <= 17 {
					history = historyCursor{}
					pending = key
				}
				invalidInput = false
				status = baseStatus
				break
			}
			if !exact && !longer {
				if pending == "" {
					invalidInput = true
				}
				status = "Unknown shortcut: " + key
				if err = cue(SoundError); err != nil {
					return result, err
				}
				if err = redraw(); err != nil {
					return result, err
				}
				continue
			}
			invalidInput = false
			for i, choice := range o.Choices {
				if choice.Key == key {
					selected = i
					break
				}
			}
			if immediate {
				c.rememberCommand(key)
				if handled, err := activate(key); err != nil {
					return result, err
				} else if handled {
					continue
				}
				return SelectionResult{Key: key}, nil
			}
			pending = key
		}
		if move != "" {
			invalidInput = false
			pending = ""
			if o.Hotspots != nil && (move == "up" || move == "down" || move == "left" || move == "right") {
				selected = o.Hotspots.move(o.Choices, selected, move)
			} else {
				b := bar()
				switch move {
				case "up", "previous":
					b.Previous()
				case "down", "next":
					b.Next()
				case "left":
					b.Left()
				case "right":
					b.Right()
				case "home":
					b.Home()
				case "end":
					b.End()
				case "pageup":
					b.PageUp()
				case "pagedown":
					b.PageDown()
				}
				selected = rows[b.Selected].choice
			}
		}
		status = baseStatus
		if err = redraw(); err != nil {
			return result, err
		}
	}
}
