package terminal

import (
	"context"
	"errors"
	"io"
	"time"
	"unicode/utf8"
)

// WaitForDismissal waits silently for one key or button press and consumes the
// entire report. The caller owns mouse tracking and any repaint on resize.
func (c *Console) WaitForDismissal(ctx context.Context, redraw func() error) error {
	var resized <-chan struct{}
	if redraw != nil {
		resized = c.Resize.Changes
	}
	read := func(readCtx context.Context, interactive bool) (byte, error) {
		for {
			if err := readCtx.Err(); err != nil {
				return 0, err
			}
			var changes <-chan struct{}
			if interactive {
				changes = resized
				if redraw != nil && c.refreshProfile() {
					if err := redraw(); err != nil {
						return 0, err
					}
				}
			}
			if len(c.pending) > 0 {
				b := c.pending[0]
				c.pending = c.pending[1:]
				return b, nil
			}
			select {
			case <-readCtx.Done():
				return 0, readCtx.Err()
			case _, ok := <-changes:
				if !ok {
					resized = nil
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
		b, err := read(ctx, true)
		if err != nil {
			return err
		}
		if c.skipLF {
			c.skipLF = false
			if b == '\n' {
				continue
			}
		}
		c.skipLF = b == '\r'
		// An Escape, UTF-8 key, or terminal report can span multiple bytes.
		// Bound the inter-byte wait so Escape works as a key on its own.
		if b == 27 || b >= utf8.RuneSelf {
			sequenceCtx, cancel := context.WithTimeout(ctx, 70*time.Millisecond)
			dismiss, err := c.dismissalKey(b, func() (byte, error) { return read(sequenceCtx, false) })
			cancel()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return err
			}
			if !dismiss {
				continue
			}
		}
		return nil
	}
}

func (c *Console) dismissalKey(first byte, read func() (byte, error)) (bool, error) {
	if first != 27 {
		data := []byte{first}
		for !utf8.FullRune(data) {
			b, err := read()
			if err != nil {
				break
			}
			if b&0xc0 != 0x80 {
				c.pending = append([]byte{b}, c.pending...)
				break
			}
			data = append(data, b)
		}
		return true, nil
	}
	first, err := read()
	if err != nil {
		return true, nil
	}
	if first >= utf8.RuneSelf {
		return c.dismissalKey(first, read)
	}
	if first != '[' && first != 'O' {
		return true, nil
	}
	sequence := []byte{first}
	for {
		if len(sequence) == 64 {
			return false, errors.Join(ErrInputLimit, ErrControlSequence)
		}
		b, err := read()
		if err != nil {
			return false, nil
		}
		sequence = append(sequence, b)
		if b >= 0x40 && b <= 0x7e && !(len(sequence) == 2 && first == '[' && b == '[') {
			break
		}
	}
	if mouse, ok := ParseSGRMouse(sequence); ok {
		return mouse.Pressed && !mouse.Motion && mouse.Button&64 == 0, nil
	}
	if string(sequence) == "[M" {
		// Terminals without SGR report three bytes for a legacy mouse event.
		button, err := read()
		if err != nil {
			return false, nil
		}
		for range 2 {
			if _, err := read(); err != nil {
				return false, nil
			}
		}
		code := int(button) - 32
		return code >= 0 && code&3 != 3 && code&(32|64) == 0, nil
	}
	return true, nil
}

// ContinueScreen reads Enter, Q+Enter or Escape without writing anything over a
// full-canvas screen. Instructions belong on the preceding screen. Notifications
// remain queued for the ordinary editor, as during a door session.
func (c *Console) ContinueScreen(ctx context.Context) error {
	read := func(readCtx context.Context) (byte, error) {
		if e := readCtx.Err(); e != nil {
			return 0, e
		}
		if len(c.pending) > 0 {
			b := c.pending[0]
			c.pending = c.pending[1:]
			return b, nil
		}
		select {
		case <-readCtx.Done():
			return 0, readCtx.Err()
		case b, ok := <-c.In:
			if !ok {
				return 0, io.EOF
			}
			return b, nil
		}
	}
	cancelChoice := false
	for {
		b, e := read(ctx)
		if e != nil {
			return e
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
			if cancelChoice {
				return ErrCancelled
			}
			return nil
		case 'q', 'Q':
			cancelChoice = true
		case 8, 127:
			cancelChoice = false
		case 3:
			return ErrInterrupted
		case 4:
			return io.EOF
		case 27:
			esc, stop := context.WithTimeout(ctx, 70*time.Millisecond)
			next, e := read(esc)
			if e != nil {
				stop()
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return ErrCancelled
			}
			if next != '[' && next != 'O' {
				c.pending = append([]byte{next}, c.pending...)
				stop()
				return ErrCancelled
			}
			size := 1
			for {
				next, e = read(esc)
				if e != nil {
					stop()
					if ctx.Err() != nil {
						return ctx.Err()
					}
					return errors.Join(ErrInputLimit, ErrControlSequence)
				}
				size++
				if size > 64 {
					stop()
					return errors.Join(ErrInputLimit, ErrControlSequence)
				}
				if next >= 0x40 && next <= 0x7e {
					break
				}
			}
			stop()
		}
	}
}
