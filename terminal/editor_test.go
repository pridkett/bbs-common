package terminal

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func textEditorConsole(input string, rows int) (*Console, *bytes.Buffer) {
	in := make(chan byte, len(input))
	for _, b := range []byte(input) {
		in <- b
	}
	close(in)
	out := new(bytes.Buffer)
	return &Console{In: in, Out: out, Profile: Profile{Cols: 80, Rows: rows}}, out
}

func TestTextEditorOverwriteDeletionAndUndo(t *testing.T) {
	for _, tc := range []struct{ name, initial, keys, want string }{
		{"overwrite unicode", "abc", "\x1b[H\x1b[2~界\x1b[2~!\x13", "界!bc"},
		{"overwrite limit", "é", "\x1b[H\x1b[2~界\x13", "界"},
		{"delete middle line", "one\ntwo\nthree", "\x1b[A\x0b\x13", "one\nthree"},
		{"undo deleted line", "one\ntwo", "\x0b\x1a\x13", "one\ntwo"},
		{"delete word", "one two three", "\x1b[H\x15\x13", " two three"},
		{"delete to end", "one two", "\x1b[H\x1b[C\x14\x13", "o"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := textEditorConsole(tc.keys, 25)
			got, action, err := c.EditText(t.Context(), "Subject", tc.initial, 100, nil)
			if err != nil || action != EditorSave || got != tc.want {
				t.Fatalf("text=%q action=%v err=%v", got, action, err)
			}
		})
	}
	b := newTextBuffer("abc", 3)
	b.position = 0
	if b.typeText("界", true) || string(b.text) != "abc" {
		t.Fatal("overwrite bypassed UTF-8 byte limit")
	}
}

func TestTextEditorWordWrapAndKeepMenu(t *testing.T) {
	b := newTextBuffer("one hello world", 100)
	l := b.layout(9)
	if strings.Join(l.rows, "|") != "one hello|world" || string(b.text) != "one hello world" {
		t.Fatalf("word wrap: %v", l.rows)
	}
	b = newTextBuffer("one 世界世界", 100)
	l = b.layout(8)
	if strings.Join(l.rows, "|") != "one |世界世界" {
		t.Fatalf("wide word wrap: %v", l.rows)
	}
	for _, rows := range []int{20, 25, 43} {
		c, out := textEditorConsole("text\x1bH\x1b[B\r\x1bK", rows)
		if rows == 20 {
			c.Profile.Cols = 40
		}
		got, action, err := c.EditTextWithOptions(t.Context(), "Subject", "", 100, TextEditorOptions{AllowLater: true}, nil)
		if err != nil || got != "text" || action != EditorLater || !strings.Contains(out.String(), "EDITOR HELP") || !strings.Contains(out.String(), "Save draft & close") {
			t.Fatalf("rows=%d text=%q action=%v err=%v", rows, got, action, err)
		}
	}
}

func TestTextEditorCursorEditingAndUnicode(t *testing.T) {
	// Split, join with Backspace, replace through Home/Delete, retain Unicode.
	c, _ := textEditorConsole("hello\rworld\x1b[H\x7f\x1b[H\x1b[3~H\x1b[F é界\x13", 25)
	got, action, err := c.EditText(context.Background(), "A subject", "", 16384, nil)
	if err != nil || action != EditorSave || got != "Helloworld é界" {
		t.Fatalf("body=%q action=%v err=%v", got, action, err)
	}
}

func TestTextEditorWrapScrollAndGeometry(t *testing.T) {
	for _, rows := range []int{25, 43} {
		initial := strings.Repeat("wide界 text ", 20) + "\n" + strings.Repeat("line\n", 50)
		c, out := textEditorConsole("\x1b[5~\x1b[6~\x13", rows)
		got, action, err := c.EditText(context.Background(), "Subject |12 %UN", initial, 16384, nil)
		if err != nil || action != EditorSave || got != initial {
			t.Fatalf("rows%d: %v", rows, err)
		}
		if !strings.Contains(out.String(), "Subject |12 %UN") || !strings.Contains(out.String(), "Esc") {
			t.Fatal("missing literal subject or controls")
		}
		if !strings.HasSuffix(out.String(), "\x1b]777;RGEDITOR;closed\x07"+Clear) {
			t.Fatal("screen not restored")
		}
	}
	model := newTextBuffer("123456界Z", 100)
	layout := model.layout(8)
	if len(layout.rows) != 2 || layout.points[7].row != 1 || layout.points[7].col != 0 {
		t.Fatalf("wide character wrap: %+v", layout)
	}
}

func TestTextEditorMenuContinueLineAndDiscard(t *testing.T) {
	c, _ := textEditorConsole("abc\x1bC!\x1bLnext prompt\r", 25)
	got, action, err := c.EditText(context.Background(), "Subject", "", 16384, nil)
	if err != nil || action != EditorLine || got != "abc!" {
		t.Fatalf("%q %v %v", got, action, err)
	}
	next, err := c.Line(context.Background(), "Next: ", 100, false, nil)
	if err != nil || next != "next prompt" {
		t.Fatalf("lookahead lost: %q %v", next, err)
	}
	c, _ = textEditorConsole("kept\x1bDN!\x1bDY", 25)
	got, action, err = c.EditText(context.Background(), "Subject", "", 16384, nil)
	if err != nil || action != EditorDiscard || got != "kept!" {
		t.Fatalf("discard: %q %v %v", got, action, err)
	}
	// A CRLF left by the line editor must not insert a blank first line.
	c, _ = textEditorConsole("\nbody\x1bS", 25)
	c.skipLF = true
	got, action, err = c.EditText(context.Background(), "Subject", "", 16384, nil)
	if err != nil || action != EditorSave || got != "body" {
		t.Fatalf("CRLF: %q %v", got, err)
	}
}

func TestTextEditorLimitUndoAndLiteralText(t *testing.T) {
	c, out := textEditorConsole("界x\x1a\x1bS", 25)
	got, action, err := c.EditText(context.Background(), "Subject", "é", 5, nil)
	if err != nil || action != EditorSave || got != "é" || !strings.Contains(out.String(), "limit") {
		t.Fatalf("limit/undo: %q %v %v", got, action, err)
	}
	c, _ = textEditorConsole("|12 %UN .\x13", 25)
	got, _, err = c.EditText(context.Background(), "Subject", "", 100, nil)
	if err != nil || got != "|12 %UN ." {
		t.Fatalf("literal/tab: %q %v", got, err)
	}
	c, _ = textEditorConsole("\x13x\x13", 25)
	got, _, err = c.EditText(context.Background(), "Subject", "", 100, nil)
	if err != nil || got != "x" {
		t.Fatalf("empty save: %q %v", got, err)
	}
}

func TestTextEditorDisconnectAndOutputFailure(t *testing.T) {
	c, _ := textEditorConsole("unsaved", 25)
	got, _, err := c.EditText(context.Background(), "Subject", "", 100, nil)
	if !errors.Is(err, io.EOF) || got != "unsaved" {
		t.Fatalf("disconnect: %q %v", got, err)
	}
	c, _ = textEditorConsole("", 25)
	c.Out = failingEditorWriter{}
	if _, _, err = c.EditText(context.Background(), "Subject", "draft", 100, nil); !errors.Is(err, ErrOutput) {
		t.Fatalf("output: %v", err)
	}
}

type failingEditorWriter struct{}

func (failingEditorWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
