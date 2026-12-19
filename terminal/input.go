package terminal

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

var ErrInputLimit = errors.New("input line exceeded its byte limit")

// ErrControlSequence is fatal to the call: bytes after an overlong escape
// sequence must not become commands at a replacement prompt.
var ErrControlSequence = errors.New("terminal control sequence exceeds its limit")

func IsLineOverflow(err error) bool {
	return errors.Is(err, ErrInputLimit) && !errors.Is(err, ErrControlSequence)
}

var ErrInterrupted = errors.New("input interrupted")
var ErrCancelled = errors.New("input cancelled")

var csiPattern = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]")

// Pump has one reader for the lifetime of a transport. Both BBS editing and door
// mode consume this same byte stream; no second reader can steal game input.
func Pump(ctx context.Context, r io.Reader) <-chan byte {
	out := make(chan byte, 4096)
	go func() {
		defer close(out)
		reader := bufio.NewReader(r)
		for {
			b, err := reader.ReadByte()
			if err != nil {
				return
			}
			select {
			case out <- b:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

type Console struct {
	// ImmediatePrefixKeys lets a single key after SubmitPrefix run without
	// Enter in immediate menus when it matches exactly and no longer code
	// shares that prefix. Longer commands and history recall still need Enter.
	ImmediatePrefixKeys bool
	// SubmitPrefix reserves a command prefix (such as "/") for editable
	// shortcuts that require Enter, even in immediate menus. Up/Down recall
	// submitted commands while editing this prefix. Empty by default.
	SubmitPrefix string
	In           <-chan byte
	Out          io.Writer
	Profile      Profile
	Resize       ResizeSource
	RedrawMenu   func() error // Repaint a menu without reading input while its prompt is active.
	TrueColor    bool         // Render forms and lightbars with the DOS RGB palette.
	NoColor      bool
	NoANSI       bool
	skipLF       bool
	pending      []byte
	history      []string
}

func (c *Console) submitted(code string) bool {
	return c.SubmitPrefix != "" && strings.HasPrefix(code, c.SubmitPrefix)
}

func (c *Console) immediateShortcut(code string, exact, longer bool) bool {
	return exact && !longer && (!c.submitted(code) ||
		c.ImmediatePrefixKeys && len(code) == len(c.SubmitPrefix)+1)
}

func (c *Console) canvasColors() ColorProfile {
	if c.TrueColor {
		return ColorProfile{Mode: ColorTrueColor}
	}
	return ColorProfile{Mode: ColorANSI16}
}

func (c *Console) Write(s string) error {
	if c.NoANSI {
		s = StripANSISequences(s)
	} else if c.NoColor {
		s = StripANSIColors(s)
	}
	n, err := io.WriteString(c.Out, s)
	if err == nil && n != len(s) {
		return io.ErrShortWrite
	}
	return err
}

// WriteContext preserves cancellable transport writes while honoring the
// caller's ANSI color preference for raw door and game output.
func (c *Console) WriteContext(ctx context.Context, p []byte) (int, error) {
	original := len(p)
	if c.NoANSI {
		p = []byte(StripANSISequences(string(p)))
	} else if c.NoColor {
		p = []byte(StripANSIColors(string(p)))
	} else {
		return WriteContext(ctx, c.Out, p)
	}
	// The runner checks how many input bytes we accepted, including any
	// display controls intentionally filtered for this caller.
	n, err := WriteContext(ctx, c.Out, p)
	if err != nil {
		return 0, err
	}
	if n != len(p) {
		return 0, io.ErrShortWrite
	}
	return original, nil
}

func (c *Console) Line(ctx context.Context, prompt string, maxBytes int, secret bool, alerts <-chan Notification) (string, error) {
	return c.input(ctx, prompt, maxBytes, secret, alerts, nil, "", false, false)
}

// EditLine resumes a non-secret line after an editor confirmation. Escape
// returns the interrupted text with ErrCancelled, leaving discard to the owner.
func (c *Console) EditLine(ctx context.Context, prompt, initial string, maxBytes int, alerts <-chan Notification) (string, error) {
	return c.input(ctx, prompt, maxBytes, false, alerts, nil, initial, true, false)
}

func (c *Console) lineEdit(ctx context.Context, prompt, initial string, maxBytes int, secret bool, alerts <-chan Notification) (string, error) {
	shown := initial
	if secret {
		shown = strings.Repeat("*", len([]rune(initial)))
	}
	if err := c.Write(prompt + shown); err != nil {
		return "", err
	}
	text := []rune(initial)
	pending := make([]byte, 0, utf8.UTFMax)
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case msg, ok := <-alerts:
			if !ok {
				alerts = nil
			} else if message := Plain(msg.Text()); message != "" {
				if err := c.Write("\r\n" + message + "\r\n" + prompt + shown); err != nil {
					return "", err
				}
			}
		case b, ok := <-c.In:
			if !ok {
				return "", io.EOF
			}
			if c.skipLF {
				c.skipLF = false
				if b == '\n' {
					continue
				}
			}
			switch b {
			case '\r', '\n':
				c.skipLF = b == '\r'
				if err := c.Write("\r\n"); err != nil {
					return "", err
				}
				return string(text), nil
			case 8, 127:
				if len(pending) > 0 {
					pending = pending[:0]
					continue
				}
				if len(text) > 0 {
					text = text[:len(text)-1]
					shown = string(text)
					if secret {
						shown = strings.Repeat("*", len(text))
					}
					if err := c.Write("\b \b"); err != nil {
						return "", err
					}
				}
			default:
				if b < 32 || b == 127 {
					continue
				}
				pending = append(pending, b)
				if !utf8.FullRune(pending) {
					continue
				}
				r, size := utf8.DecodeRune(pending)
				if r == utf8.RuneError && size == 1 {
					pending = pending[:0]
					continue
				}
				encoded := string(pending[:size])
				pending = pending[:0]
				if len(string(text))+len(encoded) > maxBytes {
					continue
				}
				text = append(text, r)
				if secret {
					shown += "*"
					if err := c.Write("*"); err != nil {
						return "", err
					}
					continue
				}
				shown += encoded
				if err := c.Write(encoded); err != nil {
					return "", err
				}
			}
		}
	}
}

// Hotkey waits for a permitted ASCII key without requiring Enter. Navigation
// sequences, empty submissions and unavailable commands cannot select actions.
func (c *Console) Hotkey(ctx context.Context, prompt, keys string, alerts <-chan Notification) (string, error) {
	if !validHotkeys(keys) {
		return "", fmt.Errorf("invalid hotkey set")
	}
	codes := make([]string, 0, len(keys))
	for _, b := range []byte(keys) {
		codes = append(codes, string(b))
	}
	return c.Shortcut(ctx, prompt, codes, alerts)
}

func (c *Console) input(ctx context.Context, prompt string, maxBytes int, secret bool, alerts <-chan Notification, keys []string, initial string, strict, allowEmpty bool) (string, error) {
	if maxBytes <= 0 || maxBytes > 16384 {
		return "", fmt.Errorf("invalid input limit")
	}
	if len(initial) > maxBytes || !utf8.ValidString(initial) || Plain(initial) != initial {
		return "", fmt.Errorf("invalid initial input")
	}
	if c.NoANSI && keys == nil {
		return c.lineEdit(ctx, prompt, initial, maxBytes, secret, alerts)
	}
	var history historyCursor
	text := []rune(initial)
	cursor := len(text)
	textBytes := len(initial)
	overflow := false
	cancelError := func() error {
		if strict && overflow {
			return errors.Join(ErrCancelled, ErrInputLimit)
		}
		return ErrCancelled
	}
	// Prefix line breaks are emitted once, never again while redrawing input.
	if index := strings.LastIndexAny(prompt, "\r\n"); index >= 0 {
		if err := c.Write(prompt[:index+1]); err != nil {
			return "", err
		}
		prompt = prompt[index+1:]
	}
	redraw := func() error {
		shown := text
		if secret {
			shown = []rune(strings.Repeat("*", len(text)))
		}
		budget := max(1, c.Profile.Cols-runewidth.StringWidth(csiPattern.ReplaceAllString(prompt, ""))-1)
		// Walk the visible window from the cursor. Re-measuring every full
		// suffix while advancing start made long-line typing cubic in line length.
		start, width := cursor, 0
		for start > 0 {
			cell := max(0, runewidth.RuneWidth(shown[start-1]))
			if width+cell >= budget {
				break
			}
			width += cell
			start--
		}
		// Do not draw an orphaned combining mark whose base scrolled offscreen.
		for start < cursor && runewidth.RuneWidth(shown[start]) == 0 {
			start++
		}
		end, total := cursor, width
		for end < len(shown) {
			cell := max(0, runewidth.RuneWidth(shown[end]))
			if total+cell > budget {
				break
			}
			total += cell
			end++
		}
		tail := total - width
		s := "\r\x1b[2K" + prompt + string(shown[start:end]) + Reset
		if tail > 0 {
			s += fmt.Sprintf("\x1b[%dD", tail)
		}
		return c.Write(s)
	}
	read := func(readctx context.Context, notify bool) (byte, error) {
		if len(c.pending) > 0 {
			b := c.pending[0]
			c.pending = c.pending[1:]
			return b, nil
		}
		for {
			activeAlerts, resized := alerts, c.Resize.Changes
			if !notify {
				activeAlerts, resized = nil, nil
			}
			select {
			case <-readctx.Done():
				return 0, readctx.Err()
			case <-resized:
				if !c.refreshProfile() {
					continue
				}
				if c.RedrawMenu != nil {
					if err := c.RedrawMenu(); err != nil {
						return 0, err
					}
				}
				if err := redraw(); err != nil {
					return 0, err
				}
			case msg, ok := <-activeAlerts:
				if !ok {
					alerts = nil
					continue
				}
				text := msg.Text()
				if text == "" {
					continue
				}
				if err := c.Write("\r\x1b[2K" + Color(14) + Plain(text) + Reset + "\r\n"); err != nil {
					return 0, err
				}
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
	if err := redraw(); err != nil {
		return "", err
	}
	for {
		b, err := read(ctx, true)
		if err != nil {
			// Strict plain-text editors can recover an interrupted line.
			// Never return secret text or an overflowed, unreviewed prefix.
			if strict && !secret && keys == nil && !overflow {
				return string(text), err
			}
			return "", err
		}
		if c.skipLF {
			c.skipLF = false
			if b == '\n' {
				continue
			}
		}
		switch b {
		case '\r', '\n':
			c.skipLF = b == '\r'
			if keys != nil {
				if allowEmpty && len(text) == 0 {
					if err = c.Write("\r\n"); err != nil {
						return "", err
					}
					return "", nil
				}
				command := string(text)
				c.rememberCommand(command)
				if exact, _ := shortcutMatch(command, keys); !exact {
					if len(text) > 0 {
						message := "Complete the command, or use Backspace to edit."
						if c.submitted(command) {
							message = "Unknown command: " + command
							text, cursor, textBytes = nil, 0, 0
							history = historyCursor{}
						}
						if err = c.Write("\r\n" + message + "\r\n"); err != nil {
							return "", err
						}
						if err = redraw(); err != nil {
							return "", err
						}
					}
					continue
				}
				if err = c.Write("\r\n"); err != nil {
					return "", err
				}
				return command, nil
			}
			if err = c.Write("\r\n"); err != nil {
				return "", err
			}
			if strict && overflow {
				return string(text), ErrInputLimit
			}
			return string(text), nil
		case 3:
			return "", ErrInterrupted
		case 4:
			if len(text) == 0 {
				return "", io.EOF
			}
			if cursor < len(text) {
				textBytes -= utf8.RuneLen(text[cursor])
				text = append(text[:cursor], text[cursor+1:]...)
			}
		case 8, 127:
			history = historyCursor{}
			if cursor > 0 {
				textBytes -= utf8.RuneLen(text[cursor-1])
				text = append(text[:cursor-1], text[cursor:]...)
				cursor--
			}
		case 27:
			escctx, cancel := context.WithTimeout(ctx, 70*time.Millisecond)
			seq := ""
			next, firstErr := read(escctx, false)
			if firstErr == nil {
				if next != '[' && next != 'O' {
					// Escape cancels, but a following ordinary key (including
					// Alt+letter input) belongs to the next prompt.
					c.pending = append([]byte{next}, c.pending...)
					cancel()
					return string(text), cancelError()
				}
				seq = string(next)
			}
			for seq != "" && len(seq) <= 64 {
				next, e := read(escctx, false)
				if e != nil {
					break
				}
				seq += string(next)
				if len(seq) > 1 && next >= 0x40 && next <= 0x7e {
					break
				}
			}
			cancel()
			if len(seq) > 64 {
				return "", errors.Join(ErrInputLimit, ErrControlSequence)
			}
			if seq == "" {
				return string(text), cancelError()
			}
			if keys != nil {
				if command, ok := c.recallCommand(&history, string(text), seq); ok {
					text, cursor, textBytes = []rune(command), len(command), len(command)
					if err = redraw(); err != nil {
						return "", err
					}
					continue
				}
				code := ""
				switch seq {
				case "[D", "OD":
					code = "LEFT_ARROW"
				case "[C", "OC":
					code = "RIGHT_ARROW"
				}
				if code != "" {
					if exact, _ := shortcutMatch(code, keys); exact {
						if err = c.Write("\r\n"); err != nil {
							return "", err
						}
						return code, nil
					}
				}
				continue
			}
			switch seq {
			case "[D", "OD":
				if cursor > 0 {
					cursor--
				}
			case "[C", "OC":
				if cursor < len(text) {
					cursor++
				}
			case "[H", "OH", "[1~", "[7~":
				cursor = 0
			case "[F", "OF", "[4~", "[8~":
				cursor = len(text)
			case "[3~":
				if cursor < len(text) {
					textBytes -= utf8.RuneLen(text[cursor])
					text = append(text[:cursor], text[cursor+1:]...)
				}
			}
		default:
			if b < 32 {
				continue
			}
			if keys != nil {
				if b == ' ' && len(text) == 0 {
					if exact, _ := shortcutMatch(" ", keys); exact {
						if err = c.Write(" \r\n"); err != nil {
							return "", err
						}
						return " ", nil
					}
				}
				if b >= 'a' && b <= 'z' {
					b -= 32
				}
				if b < 33 || b > 126 {
					continue
				}
				candidate := string(text) + string(b)
				exact, longer := shortcutMatch(candidate, keys)
				// Keep an invalid suffix visible until edited. Silently dropping
				// it could submit a different, shorter command on Enter.
				if c.submitted(candidate) {
					if len(candidate) > maxBytes+1 {
						continue
					}
				} else if !exact && !longer {
					continue
				}
				if c.immediateShortcut(candidate, exact, longer) {
					c.rememberCommand(candidate)
					if err = c.Write(string(b) + "\r\n"); err != nil {
						return "", err
					}
					return candidate, nil
				}
				history = historyCursor{}
				text = append(text, rune(b))
				textBytes++
				cursor = len(text)
				if err = redraw(); err != nil {
					return "", err
				}
				continue
			}
			data := []byte{b}
			for !utf8.FullRune(data) && len(data) < utf8.UTFMax {
				next, e := read(ctx, true)
				if e != nil {
					return "", e
				}
				if next&0xc0 != 0x80 {
					c.pending = append([]byte{next}, c.pending...)
					break
				}
				data = append(data, next)
			}
			r, size := utf8.DecodeRune(data)
			if r == utf8.RuneError && size == 1 || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				continue
			}
			runeBytes := utf8.RuneLen(r)
			if textBytes+runeBytes <= maxBytes {
				text = append(text, 0)
				copy(text[cursor+1:], text[cursor:])
				text[cursor] = r
				cursor++
				textBytes += runeBytes
			} else {
				overflow = true
			}
		}
		if err = redraw(); err != nil {
			return "", err
		}
	}
}
