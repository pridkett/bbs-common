package terminal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestComposerEditsSubjectSelectionAndPreview(t *testing.T) {
	for _, tc := range []struct{ name, subject, body, input, wantSubject, wantBody string }{
		{"subject in place", "Old subject", "Body", "\x1b[Z\x01New subject\t!\x1bOQ", "New subject", "Body!"},
		{"replace selection", "Subject", "one 世界", "\x1b[1;2D\x1b[1;2Dthere\x1bOQ", "Subject", "one there"},
		{"redo selection edit", "Subject", "one 世界", "\x1b[1;2D\x1b[1;2Dthere\x1a\x19\x1bOQ", "Subject", "one there"},
		{"preview is read only", "Subject", "", "hello\x1bOSignored\r!\x1bOQ", "Subject", "hello!"},
		{"literal pasted commands", "Subject", "", "\x1b[200~/cancel\nこんにちは\x1b[201~\x1bOQ", "Subject", "/cancel\nこんにちは"},
		{"paste with tabs and CRLF", "Subject", "", "\x1b[200~one\r\n\ttwo\x1b[201~\x1bOQ", "Subject", "one\n    two"},
		{"word navigation", "Subject", "one two", "\x1b[1;5D\x1b[1;6Cthree\x1bOQ", "Subject", "one three"},
		{"copy and paste selection", "Subject", "one two", "\x1b[1;6D\x03\x1b[F\x16\x1bOQ", "Subject", "one twotwo"},
		{"cut and paste selection", "Subject", "one two", "\x1b[1;6D\x18\x16\x1bOQ", "Subject", "one two"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := textEditorConsole(tc.input, 25)
			doc, action, err := c.EditMessage(t.Context(), EditorDocument{tc.subject, tc.body}, 16384, TextEditorOptions{}, nil)
			if err != nil || action != EditorSave || doc.Subject != tc.wantSubject || doc.Body != tc.wantBody {
				t.Fatalf("doc=%+v action=%v err=%v", doc, action, err)
			}
		})
	}
}

func TestComposerAutosaveAndCtrlSDoNotPublish(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	in := make(chan byte, 128)
	var output bytes.Buffer
	saves := make(chan EditorDocument, 10)
	type result struct {
		doc    EditorDocument
		action EditorAction
		err    error
	}
	done := make(chan result, 1)
	c := Console{In: in, Out: &output, Profile: Profile{Cols: 80, Rows: 25}}
	go func() {
		doc, action, err := c.EditMessage(ctx, EditorDocument{Subject: "Autosave subject"}, 16384, TextEditorOptions{AllowLater: true, AutosaveDelay: 10 * time.Millisecond, Checkpoint: func(_ context.Context, d EditorDocument) error { saves <- d; return nil }}, nil)
		done <- result{doc, action, err}
	}()
	send := func(text string) {
		for _, b := range []byte(text) {
			in <- b
		}
	}
	send("Kept while writing")
	select {
	case d := <-saves:
		if d.Body != "Kept while writing" {
			t.Fatal(d)
		}
	case <-ctx.Done():
		t.Fatal("autosave did not run")
	}
	select {
	case r := <-done:
		t.Fatalf("autosave exited editor: %+v", r)
	default:
	}
	send("\x13")
	select {
	case <-saves:
	case <-ctx.Done():
		t.Fatal("Ctrl+S did not save")
	}
	select {
	case r := <-done:
		t.Fatalf("Ctrl+S published or exited: %+v", r)
	default:
	}
	send("\x1b[13;5u")
	select {
	case r := <-done:
		if r.err != nil || r.action != EditorSave || r.doc.Body != "Kept while writing" {
			t.Fatal(r)
		}
	case <-ctx.Done():
		t.Fatal("explicit post did not complete")
	}
	if !strings.Contains(output.String(), "Draft saved") {
		t.Fatal("missing saved status")
	}
}

func TestComposerFailedDraftSaveStaysOpenAndCanRetry(t *testing.T) {
	c, out := textEditorConsole("\x13\x1bK\x13K", 25)
	calls := 0
	doc, action, err := c.EditMessage(t.Context(), EditorDocument{"Subject", "Keep this text"}, 16384, TextEditorOptions{AllowLater: true, Checkpoint: func(context.Context, EditorDocument) error {
		calls++
		if calls <= 2 {
			return errors.New("offline")
		}
		return nil
	}}, nil)
	if err != nil || action != EditorLater || calls != 4 || doc.Body != "Keep this text" || !strings.Contains(out.String(), "Draft not saved") {
		t.Fatalf("doc=%+v action=%v calls=%d err=%v", doc, action, calls, err)
	}
}

func TestComposerMousePlacesCaretAndClicksActions(t *testing.T) {
	// At 80x25, body starts at row 9 / column 5; the primary action is row 22.
	c, _ := textEditorConsole("\x1b[<0;7;9MX\x1b[<0;6;22M", 25)
	doc, action, err := c.EditMessage(t.Context(), EditorDocument{"Subject", "abcd"}, 16384, TextEditorOptions{}, nil)
	if err != nil || action != EditorSave || doc.Body != "abXcd" {
		t.Fatalf("mouse edit=%+v %v %v", doc, action, err)
	}
	// Clicking the subject changes its caret, rather than reusing body offsets.
	c, _ = textEditorConsole("\x1b[<0;13;6MX\x1bOQ", 25)
	doc, _, err = c.EditMessage(t.Context(), EditorDocument{"Subject", "Body"}, 16384, TextEditorOptions{}, nil)
	if err != nil || doc.Subject != "XSubject" {
		t.Fatal(doc, err)
	}
}

func TestComposerLimitsPasteAndKeepsTerminalModesBounded(t *testing.T) {
	c, out := textEditorConsole("\x1b[200~too much text\x1b[201~\x1bOQ", 20)
	c.Profile.Cols = 40
	doc, action, err := c.EditMessage(t.Context(), EditorDocument{"Subject", "ok"}, 5, TextEditorOptions{}, nil)
	if err != nil || doc.Body != "ok" || action != EditorSave || !strings.Contains(out.String(), "Nothing was inserted") {
		t.Fatal(doc, action, err)
	}
	for _, mode := range []string{"\x1b[?1002l", "\x1b[?2004l", "\x1b[?7h", "RGEDITOR;closed"} {
		if !strings.Contains(out.String(), mode) {
			t.Fatalf("missing restoration %q", mode)
		}
	}
	for _, profile := range []Profile{{Cols: 40, Rows: 20}, {Cols: 80, Rows: 25}, {Cols: 80, Rows: 43}, {Cols: 132, Rows: 50}} {
		t.Run(fmt.Sprint(profile), func(t *testing.T) {
			c, _ := textEditorConsole("\x1bOQ", profile.Rows)
			c.Profile = profile
			_, _, err := c.EditMessage(t.Context(), EditorDocument{"Long subject 世界", "e\u0301 and 世界\n" + strings.Repeat("wrapped words ", 30)}, 16384, TextEditorOptions{AllowLater: true}, nil)
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestComposerTypingGroupsUndoAndPreservesCombiningCharacters(t *testing.T) {
	c, _ := textEditorConsole("new text\x1a\x19\x1bOQ", 25)
	doc, _, err := c.EditMessage(t.Context(), EditorDocument{Subject: "Subject"}, 16384, TextEditorOptions{}, nil)
	if err != nil || doc.Body != "new text" {
		t.Fatal(doc, err)
	}
	canvas := newComposerCanvas(10, 2)
	canvas.put(1, 2, "e", composerWell, 5)
	canvas.put(1, 3, "\u0301", composerWell, 4)
	if canvas.cells[1].text != "e\u0301" {
		t.Fatalf("combining mark lost: %+v", canvas.cells)
	}
}

func TestComposerIdleTimeoutResetsOnInput(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	in := make(chan byte)
	done := make(chan error, 1)
	c := Console{In: in, Out: &bytes.Buffer{}, Profile: Profile{Cols: 80, Rows: 25}}
	go func() {
		_, _, err := c.EditMessage(ctx, EditorDocument{Subject: "Idle"}, 16384, TextEditorOptions{IdleTimeout: 100 * time.Millisecond}, nil)
		done <- err
	}()
	for _, b := range []byte("typing") {
		select {
		case in <- b:
		case err := <-done:
			t.Fatal("expired during input", err)
		}
		time.Sleep(25 * time.Millisecond)
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("idle composer never timed out")
	}
}
