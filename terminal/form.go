package terminal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

// FormField describes one editable value. Options supplies a list of
// values. EditableOptions allows typing another value. Limits count UTF-8 bytes.
// Values are literal text, never interpreted as ANSI or pipe-code color markup.
type FormField struct {
	ID, Label, Value, Help string
	MaxBytes               int
	Required, Secret       bool
	Options                []string
	OptionLabels           map[string]string // Optional display labels keyed by the stored value.
	EditableOptions        bool
	Validate               func(string) error
}

func (f FormField) optionLabel(value string) string {
	if label := f.OptionLabels[value]; label != "" {
		return label
	}
	return value
}

func (f FormField) optionMatches(option, query string) bool {
	option, label := strings.ToLower(option), strings.ToLower(f.optionLabel(option))
	query = strings.ToLower(query)
	return strings.HasPrefix(option, query) || strings.HasPrefix(label, query) ||
		query != "" && (query[0] == '+' || query[0] >= '0' && query[0] <= '9') &&
			strings.Contains(label, "(+"+strings.TrimPrefix(query, "+"))
}

type FormValues map[string]string
type FormOptions struct {
	// Underlay optionally supplies a background on entry and after each
	// full clear, including resize. It must position its own cursor.
	Underlay func(Profile) string
	// CurrentProfile is the fallback for local forms without resize events.
	CurrentProfile func() Profile

	Title, Detail string
	Emphasized    bool // Use a raised panel surface and double-line frame.
	Fields        []FormField
	Validate      func(FormValues) error
}

// Form displays a centered, scrolling modal over the current screen. The owner
// redraws its screen after return. Values are returned only on explicit Save;
// Escape/Cancel returns nil, ErrCancelled. Non-ANSI consoles use a line form.
// Tab/Shift-Tab and Up/Down move focus; Enter advances or activates a button.
// Ctrl-S saves, Ctrl-U clears, and Left/Right/Space cycle an option field.
// Mouse clicks focus fields, position the caret, open choices and activate the
// buttons. F4 opens choices from the keyboard; the wheel scrolls fields/lists.
func (c *Console) Form(ctx context.Context, o FormOptions, alerts <-chan Notification) (values FormValues, err error) {
	if len(o.Fields) == 0 || len(o.Fields) > 200 {
		return nil, fmt.Errorf("form needs 1–200 fields")
	}
	o.Fields = append([]FormField(nil), o.Fields...)
	values = make(FormValues, len(o.Fields))
	for i := range o.Fields {
		f := &o.Fields[i]
		if f.ID == "" {
			return nil, fmt.Errorf("form field needs an ID")
		}
		if _, ok := values[f.ID]; ok {
			return nil, fmt.Errorf("duplicate form field ID")
		}
		if f.MaxBytes == 0 {
			f.MaxBytes = 256
		}
		if f.MaxBytes < 1 || f.MaxBytes > 16384 {
			return nil, fmt.Errorf("invalid form field limit")
		}
		if !utf8.ValidString(f.Value) || Plain(f.Value) != f.Value {
			return nil, fmt.Errorf("form field %s needs printable UTF-8", f.ID)
		}
		for _, option := range f.Options {
			label := f.optionLabel(option)
			if Plain(label) != label || !utf8.ValidString(label) || len(option) > f.MaxBytes || !utf8.ValidString(option) || Plain(option) != option {
				return nil, fmt.Errorf("invalid form option for %s", f.ID)
			}
		}
		values[f.ID] = f.Value
	}
	validate := func() (int, error) {
		for i, f := range o.Fields {
			value := values[f.ID]
			var e error
			switch {
			case len(value) > f.MaxBytes:
				e = fmt.Errorf("maximum %d bytes", f.MaxBytes)
			case f.Required && (value == "" || (!f.Secret && strings.TrimSpace(value) == "")):
				e = fmt.Errorf("a value is required")
			case len(f.Options) > 0 && !f.EditableOptions:
				found := false
				for _, option := range f.Options {
					found = found || value == option
				}
				if !found {
					e = fmt.Errorf("choose a supported value")
				}
			}
			if e == nil && f.Validate != nil {
				e = f.Validate(value)
			}
			if e != nil {
				return i, fmt.Errorf("%s: %w", Plain(f.Label), e)
			}
		}
		if o.Validate != nil {
			return -1, o.Validate(values)
		}
		return -1, nil
	}
	if c.NoANSI {
		return c.lineForm(ctx, o, values, validate, alerts)
	}
	c.refreshProfile()
	if _, err = NewProfile(c.Profile.Cols, c.Profile.Rows); err != nil {
		return nil, err
	}
	view := newFormView(c.Profile, len(o.Fields))
	view.colors = c.canvasColors()
	page := view.page
	focus, cursor, offset := 0, len([]rune(o.Fields[0].Value)), 0
	replace := true
	status := ""
	hover := -1
	var popup *formChoicePopup
	writeFailed := false
	write := func(text string) error {
		if e := c.Write(text); e != nil {
			writeFailed = true
			return fmt.Errorf("%w: %w", ErrOutput, e)
		}
		return nil
	}
	defer func() {
		if !writeFailed {
			err = errors.Join(err, write("\x1b[?1006l\x1b[?1003l"+Reset+"\x1b[?25h"))
		}
	}()
	background := func() string {
		if o.Underlay == nil {
			return ""
		}
		return o.Underlay(c.Profile)
	}
	if err = write(background() + "\x1b[?1003h\x1b[?1006h"); err != nil {
		return nil, err
	}
	lastFrame := ""
	suspended := false
	redraw := func() error {
		if suspended {
			if lastFrame != "" {
				return nil
			}
			lastFrame = "Resize to 40 columns × 20 rows"
			return write(lastFrame)
		}
		if focus < len(o.Fields) {
			if focus < offset {
				offset = focus
			}
			if focus >= offset+page {
				offset = focus - page + 1
			}
		}
		frame := view.render(o, values, focus, hover, offset, cursor, replace, status, popup)
		if frame == lastFrame {
			return nil
		}
		err := write(frame)
		if err == nil {
			lastFrame = frame
		}
		return err
	}
	repaint := func() error {
		lastFrame = ""
		if err := write(Reset + Clear); err != nil {
			return err
		}
		if err := write(background() + "\x1b[?1003h\x1b[?1006h"); err != nil {
			return err
		}
		return redraw()
	}
	reflow := func(profile Profile) error {
		if profile == c.Profile {
			return nil
		}
		_, sizeErr := NewProfile(profile.Cols, profile.Rows)
		suspended = sizeErr != nil
		c.Profile = profile
		if !suspended {
			view = newFormView(profile, len(o.Fields))
			view.colors = c.canvasColors()
			page = view.page
		}
		hover = -1
		return repaint()
	}
	var resize <-chan time.Time
	if o.CurrentProfile != nil {
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		resize = tick.C
	}
	read := func(readctx context.Context, notify bool) (byte, error) {
		if e := readctx.Err(); e != nil {
			return 0, e
		}
		if len(c.pending) > 0 {
			b := c.pending[0]
			c.pending = c.pending[1:]
			return b, nil
		}
		for {
			a, ticks, changed := alerts, resize, c.Resize.Changes
			if !notify {
				a, ticks, changed = nil, nil, nil
			}
			select {
			case <-readctx.Done():
				return 0, readctx.Err()
			case <-ticks:
				if err := reflow(o.CurrentProfile()); err != nil {
					return 0, err
				}
			case <-changed:
				if err := reflow(c.Resize.Current()); err != nil {
					return 0, err
				}
			case n, ok := <-a:
				if !ok {
					alerts = nil
					continue
				}
				status = Plain(n.Text())
				if e := redraw(); e != nil {
					return 0, e
				}
			case b, ok := <-c.In:
				if !ok {
					return 0, io.EOF
				}
				return b, nil
			}
		}
	}
	move := func(delta int) {
		focus = (focus + delta + len(o.Fields) + 2) % (len(o.Fields) + 2)
		replace = true
		if focus < len(o.Fields) {
			cursor = len([]rune(values[o.Fields[focus].ID]))
		}
	}
	openChoices := func() {
		if focus >= len(o.Fields) || len(o.Fields[focus].Options) == 0 {
			return
		}
		popup = &formChoicePopup{}
		for i, option := range o.Fields[focus].Options {
			if option == values[o.Fields[focus].ID] {
				popup.selected = i
				break
			}
		}
	}
	for {
		if err = redraw(); err != nil {
			return nil, err
		}
		b, e := read(ctx, true)
		if e != nil {
			return nil, e
		}
		if c.skipLF {
			c.skipLF = false
			if b == '\n' {
				continue
			}
		}
		if suspended && b != 12 && b != 3 {
			continue
		}
		key, text := "", ""
		var mouse *MouseEvent
		switch b {
		case 3:
			return nil, ErrInterrupted
		case 4:
			return nil, io.EOF
		case 12:
			if err := repaint(); err != nil {
				return nil, err
			}
			continue
		case 19:
			key = "save"
		case 21:
			key = "clear"
		case 1:
			key = "home"
		case 5:
			key = "end"
		case '\t':
			key = "next"
		case '\r', '\n':
			c.skipLF = b == '\r'
			key = "enter"
		case 8, 127:
			key = "backspace"
		case 27:
			esc, cancel := context.WithTimeout(ctx, 70*time.Millisecond)
			next, e := read(esc, false)
			if e != nil || next != '[' && next != 'O' {
				cancel()
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if e == nil {
					c.pending = append([]byte{next}, c.pending...)
				}
				if popup != nil {
					popup = nil
					continue
				}
				return nil, ErrCancelled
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
				return nil, errors.Join(ErrInputLimit, ErrControlSequence)
			}
			if e != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if errors.Is(e, io.EOF) {
					return nil, e
				}
				continue
			}
			if report, ok := ParseSGRMouse(seq); ok {
				mouse = &report
				key = "mouse"
			}
			switch string(seq) {
			case "OS", "[14~", "[1;3B":
				key = "choices"
			case "[A", "OA", "[Z":
				key = "previous"
			case "[B", "OB":
				key = "next"
			case "[C", "OC":
				key = "right"
			case "[D", "OD":
				key = "left"
			case "[H", "OH", "[1~", "[7~":
				key = "home"
			case "[F", "OF", "[4~", "[8~":
				key = "end"
			case "[3~":
				key = "delete"
			case "[5~":
				key = "pageup"
			case "[6~":
				key = "pagedown"
			}
		default:
			if b < 32 {
				continue
			}
			data := []byte{b}
			for !utf8.FullRune(data) && len(data) < utf8.UTFMax {
				next, e := read(ctx, false)
				if e != nil {
					return nil, e
				}
				if next&0xc0 != 0x80 {
					c.pending = append([]byte{next}, c.pending...)
					break
				}
				data = append(data, next)
			}
			r, n := utf8.DecodeRune(data)
			if r == utf8.RuneError && n == 1 || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				continue
			}
			key, text = "text", string(r)
		}
		// An open option list owns input until chosen or dismissed. Clicking
		// elsewhere closes it without activating a control underneath it.
		if popup != nil {
			options := o.Fields[focus].Options
			r := view.popupBounds(focus, offset, len(options))
			if mouse != nil {
				x, y := mouse.Column-view.left, mouse.Row-view.top
				inside := inFormRect(r, x, y)
				switch {
				case mouse.Motion && inside && x > r.X && x < r.X+r.Width-1 && y > r.Y && y < r.Y+r.Height-1:
					index := popup.offset + y - r.Y - 1
					if index < len(options) {
						popup.selected = index
					}
				case mouse.Pressed && (mouse.Button == 64 || mouse.Button == 65) && inside:
					delta := 3
					if mouse.Button == 64 {
						delta = -3
					}
					popup.selected = max(0, min(len(options)-1, popup.selected+delta))
				case mouse.Pressed && mouse.Button == 0 && !mouse.Motion && x == r.X+r.Width-1 &&
					(y == r.Y+1 && popup.offset > 0 || y == r.Y+r.Height-2 && popup.offset+r.Height-2 < len(options)):
					if y == r.Y+1 {
						popup.selected = popup.offset - 1
					} else {
						popup.selected = popup.offset + r.Height - 2
					}
				case mouse.Pressed && mouse.Button == 0 && !mouse.Motion:
					if inside && x > r.X && x < r.X+r.Width-1 && y > r.Y && y < r.Y+r.Height-1 {
						index := popup.offset + y - r.Y - 1
						if index < len(options) {
							values[o.Fields[focus].ID] = options[index]
							cursor = len([]rune(options[index]))
							replace = true
							popup = nil
						}
					} else {
						popup = nil
					}
				}
				continue
			}
			if key != "text" && key != "backspace" && key != "clear" {
				popup.query = ""
			}
			switch key {
			case "previous":
				popup.selected = max(0, popup.selected-1)
			case "next":
				popup.selected = min(len(options)-1, popup.selected+1)
			case "pageup":
				popup.selected = max(0, popup.selected-(r.Height-2))
			case "pagedown":
				popup.selected = min(len(options)-1, popup.selected+r.Height-2)
			case "home":
				popup.selected = 0
			case "end":
				popup.selected = len(options) - 1
			case "enter":
				values[o.Fields[focus].ID] = options[popup.selected]
				cursor = len([]rune(options[popup.selected]))
				replace = true
				popup = nil
			case "choices":
				popup = nil
			case "save":
				popup = nil // Ctrl-S saves the form's confirmed values.
			case "text", "backspace", "clear":
				query := popup.query + text
				if key == "clear" {
					query = ""
				}
				if key == "backspace" {
					runes := []rune(popup.query)
					if len(runes) > 0 {
						runes = runes[:len(runes)-1]
					}
					query = string(runes)
				}
				match := func(prefix string) bool {
					for i, option := range options {
						if o.Fields[focus].optionMatches(option, prefix) {
							popup.selected = i
							popup.query = prefix
							return true
						}
					}
					return false
				}
				if !match(query) && key == "text" {
					match(text)
				}
			}
			if key != "save" {
				continue
			}
		}
		if mouse != nil {
			hit := view.hit(mouse.Column, mouse.Row, offset, len(o.Fields))
			switch {
			case mouse.Motion:
				hover = hit
			case mouse.Pressed && (mouse.Button == 64 || mouse.Button == 65) && view.contains(mouse.Column, mouse.Row):
				delta := 3
				if mouse.Button == 64 {
					delta = -3
				}
				focus = max(0, min(len(o.Fields)-1, min(focus, len(o.Fields)-1)+delta))
				cursor = len([]rune(values[o.Fields[focus].ID]))
				replace = true
			case mouse.Pressed && mouse.Button == 0 && mouse.Column == view.left+view.width-1 &&
				(mouse.Row == view.top+3 && offset > 0 || mouse.Row == view.top+page+2 && offset+page < len(o.Fields)):
				focus = offset
				if mouse.Row == view.top+3 {
					focus = max(0, offset-1)
				} else {
					focus = min(len(o.Fields)-1, offset+page)
				}
				cursor = len([]rune(values[o.Fields[focus].ID]))
				replace = true
			case mouse.Pressed && mouse.Button == 0 && hit >= 0:
				oldFocus, oldCursor := focus, cursor
				focus = hit
				hover = hit
				replace = true
				if focus >= len(o.Fields) {
					key = "enter"
					break
				}
				f := o.Fields[focus]
				cursor = len([]rune(values[f.ID]))
				x := mouse.Column - view.left
				if f.EditableOptions && len(f.Options) > 0 && x == view.valueX+view.valueWidth {
					openChoices()
				} else if !f.EditableOptions && len(f.Options) > 0 && x >= view.valueX-1 && x <= view.valueX+view.valueWidth {
					if x == view.valueX-1 {
						key = "left"
					} else if len(f.Options) <= 2 {
						key = "right"
					} else {
						openChoices()
					}
				} else if (len(f.Options) == 0 || f.EditableOptions) && x >= view.valueX && x < view.valueX+view.valueWidth {
					position := 0
					if oldFocus == focus {
						position = oldCursor
					}
					cursor = formCursorAt(formDisplayValue(f, values[f.ID]), position, view.valueWidth, x-view.valueX)
					replace = false
				}
			}
			if key == "mouse" {
				continue
			}
		}
		if key == "choices" {
			openChoices()
			continue
		}
		if key == "text" && text == " " && focus >= len(o.Fields) {
			key = "enter"
		}
		if key == "save" || key == "enter" && focus == len(o.Fields) {
			index, e := validate()
			if e == nil {
				return values, nil
			}
			status = e.Error()
			if index >= 0 {
				focus = index
				cursor = len([]rune(values[o.Fields[focus].ID]))
				replace = true
			}
			continue
		}
		if key == "enter" && focus == len(o.Fields)+1 {
			return nil, ErrCancelled
		}
		switch key {
		case "next", "enter":
			move(1)
			continue
		case "previous":
			move(-1)
			continue
		case "pageup":
			move(-min(page, focus))
			continue
		case "pagedown":
			move(min(page, len(o.Fields)-min(focus, len(o.Fields))))
			continue
		}
		if focus >= len(o.Fields) {
			if key == "left" || key == "right" {
				if focus == len(o.Fields) {
					focus++
				} else {
					focus--
				}
			}
			continue
		}
		f := o.Fields[focus]
		runes := []rune(values[f.ID])
		cursor = min(cursor, len(runes))
		if len(f.Options) > 0 && !f.EditableOptions {
			index := 0
			for i, v := range f.Options {
				if v == values[f.ID] {
					index = i
				}
			}
			switch {
			case key == "left":
				index = (index + len(f.Options) - 1) % len(f.Options)
				values[f.ID] = f.Options[index]
				replace = true
			case key == "right" || key == "text" && text == " ":
				values[f.ID] = f.Options[(index+1)%len(f.Options)]
				replace = true
			case key == "text":
				prefix := text
				if !replace {
					prefix = string(runes) + text
				}
				found := false
				for _, v := range f.Options {
					if strings.HasPrefix(strings.ToLower(v), strings.ToLower(prefix)) {
						values[f.ID] = prefix
						found = true
						break
					}
				}
				if found {
					for _, v := range f.Options {
						if strings.EqualFold(v, prefix) {
							values[f.ID] = v
							break
						}
					}
					replace = false
				}
			case key == "clear":
				values[f.ID] = ""
				replace = true
			case key == "backspace":
				if len(runes) > 0 {
					values[f.ID] = string(runes[:len(runes)-1])
				}
				replace = false
			}
			continue
		}
		switch key {
		case "home":
			cursor = 0
			replace = false
		case "end":
			cursor = len(runes)
			replace = false
		case "left":
			cursor = max(0, cursor-1)
			replace = false
		case "right":
			cursor = min(len(runes), cursor+1)
			replace = false
		case "clear":
			runes = nil
			cursor = 0
			replace = false
		case "backspace":
			if cursor > 0 {
				runes = append(runes[:cursor-1], runes[cursor:]...)
				cursor--
			}
			replace = false
		case "delete":
			if cursor < len(runes) {
				runes = append(runes[:cursor], runes[cursor+1:]...)
			}
			replace = false
		case "text":
			if replace {
				runes = nil
				cursor = 0
			}
			next := string(runes[:cursor]) + text + string(runes[cursor:])
			if len(next) <= f.MaxBytes {
				runes = []rune(next)
				cursor++
			}
			replace = false
		}
		values[f.ID] = string(runes)
	}
}

func (c *Console) lineForm(ctx context.Context, o FormOptions, values FormValues, validate func() (int, error), alerts <-chan Notification) (FormValues, error) {
	if e := c.Write("\r\n" + Plain(o.Title) + "\r\n" + Plain(o.Detail) + "\r\n"); e != nil {
		return nil, e
	}
	for {
		for _, f := range o.Fields {
			shown := values[f.ID]
			if f.Secret {
				shown = "hidden"
			}
			hint := "Enter keeps, - clears"
			if len(f.Options) > 12 {
				hint = "Enter keeps, ?text searches"
			} else if len(f.Options) > 0 {
				labels := make([]string, len(f.Options))
				for i, value := range f.Options {
					labels[i] = f.optionLabel(value)
				}
				hint += "; " + strings.Join(labels, "/")
			}
			limit := f.MaxBytes
			if len(f.Options) > 12 {
				limit = max(limit, 64)
			}
			for {
				v, e := c.Line(ctx, Plain(f.Label)+" ["+Plain(shown)+"] ("+hint+"): ", limit, f.Secret, alerts)
				if e != nil {
					return nil, e
				}
				if len(f.Options) > 12 && strings.HasPrefix(v, "?") {
					if e = c.writeFormMatches(f, strings.TrimSpace(v[1:])); e != nil {
						return nil, e
					}
					continue
				}
				if v == "-" && !f.Secret {
					values[f.ID] = ""
				} else if v != "" {
					for _, option := range f.Options {
						if strings.EqualFold(option, v) || strings.EqualFold(f.optionLabel(option), v) {
							v = option
							break
						}
					}
					values[f.ID] = v
				}
				break
			}
		}
		if _, e := validate(); e != nil {
			if e = c.Write(Plain(e.Error()) + "\r\n"); e != nil {
				return nil, e
			}
			continue
		}
		v, e := c.Line(ctx, "Save changes? [Y/N] (E edits): ", 1, false, alerts)
		if e != nil {
			return nil, e
		}
		switch strings.ToUpper(v) {
		case "Y":
			return values, nil
		case "E":
			continue
		default:
			return nil, ErrCancelled
		}
	}
}

func (c *Console) writeFormMatches(f FormField, query string) error {
	if query == "" {
		return c.Write("Type ? followed by a few letters to find an option.\r\n")
	}
	count := 0
	for _, option := range f.Options {
		if !f.optionMatches(option, query) {
			continue
		}
		if count == 10 {
			return c.Write("More results. Enter a longer search.\r\n")
		}
		if err := c.Write("  " + option + "  " + f.optionLabel(option) + "\r\n"); err != nil {
			return err
		}
		count++
	}
	if count == 0 {
		return c.Write("No matching options.\r\n")
	}
	return nil
}

// Keep the caret and a terminal-cell-sized window visible without repeatedly
// measuring every suffix of a long field. Wide runes and combining marks count
// as cells, while editing positions remain rune indices.
func formWindow(value string, cursor, width int) (string, int) {
	runes := []rune(value)
	start, col := formWindowStart(runes, cursor, width)
	return runewidth.Truncate(string(runes[start:]), width, ""), col
}
func formWindowStart(runes []rune, cursor, width int) (int, int) {
	cursor = min(cursor, len(runes))
	start, col := cursor, 0
	for start > 0 {
		cell := max(0, runewidth.RuneWidth(runes[start-1]))
		if col+cell >= width {
			break
		}
		col += cell
		start--
	}
	for start < cursor && runewidth.RuneWidth(runes[start]) == 0 {
		start++
	}
	return start, col
}
