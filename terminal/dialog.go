package terminal

import (
	"context"
	"errors"
	"strings"

	"github.com/pridkett/bbs-common/wrap"
)

// DefaultDialogTheme is a dark blue modal with a teal lightbar.
var DefaultDialogTheme = DialogTheme{
	Lightbar: LightbarTheme{
		Normal:      Style{Foreground: RGB(230, 241, 252), Background: RGB(18, 28, 44)},
		Hotkey:      Style{Foreground: RGB(255, 210, 137), Background: RGB(18, 28, 44)},
		Selected:    Style{Foreground: RGB(10, 25, 38), Background: RGB(131, 231, 220)},
		SelectedKey: Style{Foreground: RGB(10, 25, 38), Background: RGB(131, 231, 220), Bold: true},
	},
	Frame: RGB(97, 210, 210),
}

// DialogTheme colors a boxed dialog.
type DialogTheme struct {
	Lightbar LightbarTheme
	Frame    RGBColor
}

// DialogOptions describes a boxed message with a lightbar of choices.
// Selection supplies the title, message (Detail), choices, sections and the
// highlighted choice; its Artwork, Layout and Theme are set by Dialog.
type DialogOptions struct {
	Selection SelectionOptions
	Theme     *DialogTheme // DefaultDialogTheme when nil.
	MaxWidth  int          // Widest box in cells; 78 when zero.
}

// Dialog draws a centered-left box holding the title, the word-wrapped
// message and the choices as a lightbar, and returns the chosen key. Escape
// returns ErrCancelled. Consoles without ANSI ask on plain lines instead.
func (c *Console) Dialog(ctx context.Context, o DialogOptions, alerts <-chan Notification) (SelectionResult, error) {
	options := o.Selection
	if len(options.Choices) == 0 {
		return SelectionResult{}, errors.New("dialog needs a choice")
	}
	c.refreshProfile()
	profile := c.Profile
	maxWidth := o.MaxWidth
	if maxWidth <= 0 {
		maxWidth = 78
	}
	width := min(maxWidth, profile.Cols-2)
	lines := wrap.Text(options.Detail, width-6)
	if c.NoANSI {
		return c.lineDialog(ctx, options, lines, alerts)
	}
	theme := DefaultDialogTheme
	if o.Theme != nil {
		theme = *o.Theme
	}
	lines = lines[:min(len(lines), max(0, profile.Rows-11))]
	firstRow := 4 + len(lines)
	rows := len(options.Choices)
	for _, decoration := range options.Decorations {
		if decoration.Section != nil {
			rows++
		}
	}
	visibleRows := min(max(3, rows), profile.Rows-firstRow-4)
	height := firstRow + visibleRows + 3
	frame := Style{Foreground: theme.Frame, Background: theme.Lightbar.Normal.Background}
	heading := frame
	heading.Bold = true
	canvas, err := NewCanvas(width, height, c.canvasColors(), theme.Lightbar.Normal)
	if err != nil {
		return SelectionResult{}, err
	}
	if err := canvas.Panel(Rect{Width: width, Height: height}, options.Title, PanelTheme{Frame: frame, Shadow: frame, Title: heading}); err != nil {
		return SelectionResult{}, err
	}
	for i, line := range lines {
		canvas.Text(2, i+2, line, theme.Lightbar.Normal)
	}
	for _, row := range []int{firstRow - 2, firstRow + visibleRows - 1} {
		canvas.Text(0, row, "├"+strings.Repeat("─", width-2)+"┤", frame)
	}
	layout := SelectionLayout{Row: firstRow, Column: 3, Width: width - 4, Height: visibleRows,
		ScreenCols: profile.Cols, ScreenRows: profile.Rows}
	options.Artwork, options.Layout = canvas.Render(), &layout
	options.Theme, options.Immediate = &theme.Lightbar, true
	return c.Select(ctx, options, alerts)
}

func (c *Console) lineDialog(ctx context.Context, o SelectionOptions, lines []string, alerts <-chan Notification) (SelectionResult, error) {
	var out strings.Builder
	out.WriteString("\r\n" + Plain(o.Title) + "\r\n")
	for _, line := range lines {
		out.WriteString(Plain(line) + "\r\n")
	}
	keys := make([]string, 0, len(o.Choices))
	for _, choice := range o.Choices {
		if section := o.Decorations[choice.Key].Section; section != nil {
			out.WriteString("\r\n")
			if *section != "" {
				out.WriteString(Plain(*section) + "\r\n")
			}
		}
		keys = append(keys, choice.Key)
		out.WriteString("[" + choice.Key + "] " + Plain(choice.Label) + "\r\n")
	}
	if err := c.Write(out.String()); err != nil {
		return SelectionResult{}, err
	}
	key, err := c.Shortcut(ctx, "Choose an action: ", keys, alerts)
	return SelectionResult{Key: key, Selected: key}, err
}

// Confirm asks a yes-or-no question in a dialog. Escape answers no.
func (c *Console) Confirm(ctx context.Context, title, question, action string, alerts <-chan Notification) (bool, error) {
	result, err := c.Dialog(ctx, DialogOptions{Selection: SelectionOptions{Title: title, Detail: question, Initial: "N",
		Choices: []Choice{{Key: "N", Label: "Cancel"}, {Key: "Y", Label: action}}}}, alerts)
	if errors.Is(err, ErrCancelled) {
		return false, nil
	}
	return result.Key == "Y", err
}

// Alert shows a message in a dialog until the caller continues.
func (c *Console) Alert(ctx context.Context, title, message string, alerts <-chan Notification) error {
	_, err := c.Dialog(ctx, DialogOptions{Selection: SelectionOptions{Title: title, Detail: message,
		Choices: []Choice{{Key: "B", Label: "Continue"}}}}, alerts)
	if errors.Is(err, ErrCancelled) {
		return nil
	}
	return err
}
