package terminal

import (
	"bytes"
	"context"
	"errors"
	"github.com/mattn/go-runewidth"
	"strings"
	"testing"
	"time"
)

func TestLineEditingAndCRLF(t *testing.T) {
	var out bytes.Buffer
	c := Console{In: Pump(context.Background(), strings.NewReader("ac\x1b[Db\x1b[F\x7fC\r\nnext\r")), Out: &out, Profile: Profile{Cols: 80, Rows: 25}}
	line, err := c.Line(context.Background(), "> ", 40, false, nil)
	if err != nil || line != "abC" {
		t.Fatalf("edited line %q %v", line, err)
	}
	line, err = c.Line(context.Background(), "> ", 40, false, nil)
	if err != nil || line != "next" {
		t.Fatalf("CRLF created extra input: %q %v", line, err)
	}
}

func TestConsoleNoColorStripsSGRButPreservesLayoutControls(t *testing.T) {
	var out bytes.Buffer
	c := Console{Out: &out, NoColor: true}
	if err := c.Write("\x1b[91mred\x1b[0m\x1b[2J\x1b[5;8Hplain"); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "red\x1b[2J\x1b[5;8Hplain"; got != want {
		t.Fatalf("color-disabled output = %q, want %q", got, want)
	}
}

func TestConsoleNoANSIStripsControlsAndUsesPlainLineEditing(t *testing.T) {
	var out bytes.Buffer
	c := Console{In: Pump(context.Background(), strings.NewReader("abc\x7fd\r\nnext\r")), Out: &out, Profile: Profile{Cols: 80, Rows: 25}, NoANSI: true}
	if err := c.Write("\x1b[2J\x1b[31mready\x1b[0m"); err != nil {
		t.Fatal(err)
	}
	line, err := c.EditLine(context.Background(), "Name: ", "", 20, nil)
	if err != nil || line != "abd" {
		t.Fatalf("plain line = %q, %v", line, err)
	}
	line, err = c.Line(context.Background(), "Next: ", 20, false, nil)
	if err != nil || line != "next" {
		t.Fatalf("CRLF plain line = %q, %v", line, err)
	}
	if strings.Contains(out.String(), "\x1b") || !strings.Contains(out.String(), "readyName: abc\b \bd\r\n") {
		t.Fatalf("non-ANSI output = %q", out.String())
	}
}
func TestSecretAndNotificationRedraw(t *testing.T) {
	var out bytes.Buffer
	alerts := make(chan Notification, 1)
	alerts <- TextNotification("Alice > hello")
	close(alerts)
	c := Console{In: Pump(context.Background(), strings.NewReader("secret value\r")), Out: &out, Profile: Profile{Cols: 80, Rows: 25}}
	line, err := c.Line(context.Background(), "Password: ", 128, true, alerts)
	if err != nil || line != "secret value" {
		t.Fatal(line, err)
	}
	if strings.Contains(out.String(), "secret value") {
		t.Fatal("password echoed")
	}
}
func TestLineCancellationAndBounds(t *testing.T) {
	var out bytes.Buffer
	c := Console{In: Pump(context.Background(), strings.NewReader("abcdef\r\x03")), Out: &out, Profile: Profile{Cols: 80, Rows: 25}}
	line, err := c.Line(context.Background(), "> ", 3, false, nil)
	if err != nil || line != "abc" {
		t.Fatal(line, err)
	}
	if _, err = c.Line(context.Background(), "> ", 3, false, nil); !errors.Is(err, ErrInterrupted) {
		t.Fatal(err)
	}
}

func TestPromptNewlineIsNotRepeatedOnRedraw(t *testing.T) {
	var out bytes.Buffer
	c := Console{In: Pump(context.Background(), strings.NewReader("abc\r")), Out: &out, Profile: Profile{Cols: 80, Rows: 25}}
	if _, err := c.Line(context.Background(), "\r\nYour choice: ", 20, false, nil); err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(out.String(), "\r\n"); count != 2 {
		t.Fatalf("redraw inserted %d line breaks; want prefix and submit only", count)
	}
}

func TestInvalidUTF8DoesNotConsumeSubmitOrFollowingInput(t *testing.T) {
	var out bytes.Buffer
	c := Console{In: Pump(context.Background(), strings.NewReader("\xc2\rx\r")), Out: &out, Profile: Profile{Cols: 80, Rows: 25}}
	first, err := c.Line(context.Background(), "> ", 20, false, nil)
	if err != nil || first != "" {
		t.Fatalf("first line %q %v", first, err)
	}
	second, err := c.Line(context.Background(), "> ", 20, false, nil)
	if err != nil || second != "x" {
		t.Fatalf("following line %q %v", second, err)
	}
}

func TestHotkeyIgnoresNavigationAndNeedsNoEnter(t *testing.T) {
	var out bytes.Buffer
	c := Console{In: Pump(context.Background(), strings.NewReader("\r\nx\x1b[Dmnext\r")), Out: &out, Profile: Profile{Cols: 80, Rows: 25}}
	key, err := c.Hotkey(context.Background(), "Choice: ", "MG", nil)
	if err != nil || key != "M" {
		t.Fatalf("hotkey %q %v", key, err)
	}
	line, err := c.Line(context.Background(), "Next: ", 20, false, nil)
	if err != nil || line != "next" {
		t.Fatalf("hotkey stole following input: %q %v", line, err)
	}
}

func TestHotkeyHonorsCancellationAndCRLFFromPreviousLine(t *testing.T) {
	var out bytes.Buffer
	c := Console{In: Pump(context.Background(), strings.NewReader("login\r\ng\x03")), Out: &out, Profile: Profile{Cols: 80, Rows: 25}}
	if _, err := c.Line(context.Background(), "Alias: ", 20, false, nil); err != nil {
		t.Fatal(err)
	}
	if key, err := c.Hotkey(context.Background(), "Choice: ", "G", nil); err != nil || key != "G" {
		t.Fatalf("CRLF/hotkey %q %v", key, err)
	}
	if _, err := c.Hotkey(context.Background(), "Choice: ", "G", nil); !errors.Is(err, ErrInterrupted) {
		t.Fatal(err)
	}
}

func TestEscapePreservesFollowingNonSequenceKey(t *testing.T) {
	var out bytes.Buffer
	c := Console{In: Pump(context.Background(), strings.NewReader("\x1bW")), Out: &out, Profile: Profile{Cols: 80, Rows: 25}}
	if _, err := c.Hotkey(context.Background(), "Choice: ", "W", nil); !errors.Is(err, ErrCancelled) {
		t.Fatalf("escape should cancel: %v", err)
	}
	if key, err := c.Hotkey(context.Background(), "Choice: ", "W", nil); err != nil || key != "W" {
		t.Fatalf("following key was lost: %q %v", key, err)
	}
}

func TestMaximumBodyLineHasBoundedRedrawOutput(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	value := strings.Repeat("x", 16384)
	var out bytes.Buffer
	c := Console{In: Pump(ctx, strings.NewReader(value+"\r")), Out: &out, Profile: Profile{Cols: 80, Rows: 25}}
	got, e := c.Line(ctx, "> ", 16384, false, nil)
	if e != nil || got != value {
		t.Fatalf("maximum line length=%d err=%v", len(got), e)
	}
	if out.Len() > 2*1024*1024 {
		t.Fatalf("redraw output grew with hidden prefix: %d", out.Len())
	}
}
func TestWideAndCombiningInputStaysWithinViewport(t *testing.T) {
	value := strings.Repeat("界e\u0301", 100)
	var out bytes.Buffer
	c := Console{In: Pump(context.Background(), strings.NewReader(value+"\x1b[H\x1b[C\x1b[F\r")), Out: &out, Profile: Profile{Cols: 80, Rows: 25}}
	got, e := c.Line(context.Background(), "> ", 4096, false, nil)
	if e != nil || got != value {
		t.Fatal("wide input changed", e)
	}
	for _, frame := range strings.Split(out.String(), "\r\x1b[2K") {
		text := csiPattern.ReplaceAllString(frame, "")
		text = strings.TrimSuffix(text, "\r\n")
		if runewidth.StringWidth(text) >= 80 {
			t.Fatalf("viewport wrapped: width=%d", runewidth.StringWidth(text))
		}
	}
}

func TestEditorOverflowIsReportedWithoutChangingOrdinaryFieldBounds(t *testing.T) {
	var out bytes.Buffer
	c := Console{In: Pump(context.Background(), strings.NewReader("abcdef\r")), Out: &out, Profile: Profile{Cols: 80, Rows: 25}}
	got, e := c.EditLine(context.Background(), "> ", "", 3, nil)
	if got != "abc" || !errors.Is(e, ErrInputLimit) {
		t.Fatalf("overflow was silent: %q %v", got, e)
	}
	c = Console{In: Pump(context.Background(), strings.NewReader("界a\x1b[D\x1b[3~b\r")), Out: &out, Profile: Profile{Cols: 80, Rows: 25}}
	got, e = c.EditLine(context.Background(), "> ", "", 4, nil)
	if got != "界b" || e != nil {
		t.Fatalf("byte count after delete: %q %v", got, e)
	}
}

func TestControlSequenceFailureIsNotRecoverableLineOverflow(t *testing.T) {
	for _, mode := range []string{"line", "shortcut", "lightbar"} {
		c, _ := selector(t, "\x1b["+strings.Repeat("1", 80)+"mG\r", 25)
		var err error
		switch mode {
		case "line":
			_, err = c.EditLine(context.Background(), "> ", "", 400, nil)
		case "shortcut":
			_, err = c.Shortcut(context.Background(), "> ", []string{"G"}, nil)
		case "lightbar":
			_, err = c.Select(context.Background(), selectOptions(), nil)
		}
		if !errors.Is(err, ErrControlSequence) || !errors.Is(err, ErrInputLimit) || IsLineOverflow(err) {
			t.Fatalf("%s: %v", mode, err)
		}
	}
	c, _ := selector(t, strings.Repeat("x", 401)+"\r", 25)
	if _, err := c.EditLine(context.Background(), "> ", "", 400, nil); !IsLineOverflow(err) {
		t.Fatal("ordinary overflow stopped being recoverable", err)
	}
}

type notificationFunc func() string

func (n notificationFunc) Text() string { return n() }
func TestFilteredNotificationsPreserveInputAndSelection(t *testing.T) {
	for _, mode := range []string{"line", "lightbar"} {
		t.Run(mode, func(t *testing.T) {
			var out bytes.Buffer
			in := make(chan byte, 3)
			alerts := make(chan Notification, 2)
			filtered := false
			sent := false
			alerts <- notificationFunc(func() string { filtered = true; return "" })
			alerts <- TextNotification("Private page from Bob |12%UN")
			c := Console{In: in, Out: selectionWriter(func(p []byte) (int, error) {
				n, err := out.Write(p)
				if !sent && strings.Contains(out.String(), "Private page from Bob") {
					sent = true
					if mode == "line" {
						in <- 'l'
						in <- 'o'
					}
					in <- '\r'
				}
				return n, err
			}), Profile: Profile{Cols: 80, Rows: 25}}
			if mode == "line" {
				line, err := c.EditLine(context.Background(), "> ", "hel", 400, alerts)
				if err != nil || line != "hello" {
					t.Fatal(line, err)
				}
			} else {
				r, err := c.Select(context.Background(), selectOptions(), alerts)
				if err != nil || r.Key != "B" {
					t.Fatal(r, err)
				}
			}
			if !filtered || !sent || !strings.Contains(out.String(), "|12%UN") {
				t.Fatal("notification was not materialized literally by the owner")
			}
		})
	}
}
