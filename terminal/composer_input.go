package terminal

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type composerKey struct {
	key, text string
	mouse     MouseEvent
}

func (e *messageEditor) readByte(ctx context.Context, interactive bool) (byte, error) {
	if e.options.IdleTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.options.IdleTimeout)
		defer cancel()
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if len(e.console.pending) > 0 {
		b := e.console.pending[0]
		e.console.pending = e.console.pending[1:]
		return b, nil
	}
	for {
		var saves <-chan time.Time
		var alerts <-chan Notification
		var resized <-chan struct{}
		if interactive {
			alerts = e.alerts
			resized = e.console.Resize.Changes
			if _, err := e.reflow(); err != nil {
				return 0, err
			}
			if e.timer != nil {
				saves = e.timer.C
			}
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-resized:
			continue
		case b, ok := <-e.console.In:
			if !ok {
				return 0, io.EOF
			}
			return b, nil
		case notification, ok := <-alerts:
			if !ok {
				e.alerts = nil
				continue
			}
			e.notice = Plain(notification.Text())
			if err := e.render(); err != nil {
				return 0, err
			}
		case <-saves:
			if e.dirty {
				_ = e.saveDraft(ctx)
			}
			if err := e.render(); err != nil {
				return 0, err
			}
		}
	}
}

func (e *messageEditor) readKey(ctx context.Context) (composerKey, error) {
	b, err := e.readByte(ctx, true)
	if err != nil {
		return composerKey{}, err
	}
	if e.console.skipLF {
		e.console.skipLF = false
		if b == '\n' {
			return composerKey{}, nil
		}
	}
	if b == 27 {
		esc, cancel := context.WithTimeout(ctx, 70*time.Millisecond)
		defer cancel()
		next, readErr := e.readByte(esc, false)
		if ctx.Err() != nil {
			return composerKey{}, ctx.Err()
		}
		if readErr != nil || next != '[' && next != 'O' {
			if readErr == nil {
				e.console.pending = append([]byte{next}, e.console.pending...)
			}
			return composerKey{key: "escape"}, nil
		}
		sequence := []byte{next}
		for len(sequence) <= 64 {
			next, readErr = e.readByte(esc, false)
			if readErr != nil {
				return composerKey{}, ctx.Err()
			}
			sequence = append(sequence, next)
			if next >= 0x40 && next <= 0x7e {
				break
			}
		}
		if len(sequence) > 64 {
			return composerKey{}, errors.Join(ErrInputLimit, ErrControlSequence)
		}
		if mouse, ok := ParseSGRMouse(sequence); ok {
			if changed, err := e.reflow(); changed || err != nil {
				return composerKey{}, err
			}
			return composerKey{key: "mouse", mouse: mouse}, nil
		}
		if string(sequence) == "[200~" {
			return e.readPaste(ctx)
		}
		return composerKey{key: string(sequence)}, nil
	}
	switch b {
	case '\r', '\n':
		e.console.skipLF = b == '\r'
		return composerKey{key: "enter"}, nil
	case '\t':
		return composerKey{key: "tab"}, nil
	case 8, 127:
		return composerKey{key: "backspace"}, nil
	case 1:
		return composerKey{key: "select-all"}, nil
	case 3:
		selected := e.body
		if e.focus == 0 {
			selected = e.subject
		}
		start, end := selected.selection()
		if e.mode == "edit" && start != end {
			return composerKey{key: "copy"}, nil
		}
		return composerKey{}, ErrInterrupted
	case 4:
		return composerKey{}, io.EOF
	case 5:
		return composerKey{key: "end"}, nil
	case 11:
		return composerKey{key: "delete-line"}, nil
	case 19:
		return composerKey{key: "save-draft"}, nil
	case 20:
		return composerKey{key: "delete-to-end"}, nil
	case 21:
		return composerKey{key: "delete-word"}, nil
	case 22:
		return composerKey{key: "paste-local"}, nil
	case 23:
		return composerKey{key: "delete-previous-word"}, nil
	case 24:
		return composerKey{key: "cut"}, nil
	case 25:
		return composerKey{key: "redo"}, nil
	case 26:
		return composerKey{key: "undo"}, nil
	}
	if b < 32 {
		return composerKey{}, nil
	}
	data := []byte{b}
	for !utf8.FullRune(data) && len(data) < utf8.UTFMax {
		next, err := e.readByte(ctx, false)
		if err != nil {
			return composerKey{}, err
		}
		if next&0xc0 != 0x80 {
			e.console.pending = append([]byte{next}, e.console.pending...)
			break
		}
		data = append(data, next)
	}
	r, n := utf8.DecodeRune(data)
	if r == utf8.RuneError && n == 1 || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
		return composerKey{}, nil
	}
	return composerKey{key: "text", text: string(r)}, nil
}

func (e *messageEditor) readPaste(ctx context.Context) (composerKey, error) {
	var data []byte
	for len(data) <= 65536 {
		b, err := e.readByte(ctx, false)
		if err != nil {
			return composerKey{}, err
		}
		data = append(data, b)
		if strings.HasSuffix(string(data[max(0, len(data)-6):]), "\x1b[201~") {
			data = data[:len(data)-6]
			if !utf8.Valid(data) {
				e.notice = "Paste wasn't valid UTF-8; your message is unchanged."
				return composerKey{}, nil
			}
			text := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
			text = strings.ReplaceAll(text, "\t", "    ")
			for _, r := range text {
				if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
					e.notice = "Paste contained control characters; your message is unchanged."
					return composerKey{}, nil
				}
			}
			return composerKey{key: "paste", text: text}, nil
		}
	}
	return composerKey{}, errors.Join(ErrInputLimit, ErrControlSequence)
}
