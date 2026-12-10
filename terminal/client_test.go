package terminal

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

type interruptedDisplay struct{ first bool }

func (r *interruptedDisplay) Read(p []byte) (int, error) {
	if r.first {
		return 0, io.ErrUnexpectedEOF
	}
	r.first = true
	return copy(p, "\x1b[?25l"), nil
}
func TestClientRestoresCursorAfterServerDisconnect(t *testing.T) {
	for _, in := range []io.Reader{strings.NewReader("\x1b[?25l"), &interruptedDisplay{}} {
		var out bytes.Buffer
		err := CopyOutput(&out, in)
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatal(err)
		}
		if out.String() != "\x1b[?25l\x1b[?1006l\x1b[?1003l\x1b[?1002l\x1b[?1000l\x1b[?2004l\x1b[?1049l\x1b[?7h"+Reset+"\x1b[?25h" {
			t.Fatalf("display not restored after loss: %q", out.String())
		}
	}
	sentinel := errors.New("stdout failed")
	if err := CopyOutput(selectionWriter(func([]byte) (int, error) { return 0, sentinel }), strings.NewReader("")); !errors.Is(err, sentinel) {
		t.Fatal("lost cleanup error", err)
	}
}
