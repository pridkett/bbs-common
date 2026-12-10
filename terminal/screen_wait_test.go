package terminal

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func screenInput(text string) *Console {
	in := make(chan byte, len(text))
	for _, b := range []byte(text) {
		in <- b
	}
	close(in)
	return &Console{In: in, Out: &bytes.Buffer{}, Profile: Profile{Cols: 80, Rows: 25}}
}

func TestScreenDismissalConsumesOneCompleteKeyOrPress(t *testing.T) {
	for _, input := range []string{
		" ", "q", "\r\n", "é", "\x1bé", "\x1b[A", "\x1bOP", "\x1b[[A",
		"\x1b[<0;60;10m\x1b[<64;60;10M\x1b[<32;60;10M\x1b[<2;60;10M",
		"\x1b[M #$",
	} {
		c := screenInput(input + "next\r")
		if err := c.WaitForDismissal(t.Context(), nil); err != nil {
			t.Fatalf("%q: %v", input, err)
		}
		if c.Out.(*bytes.Buffer).Len() != 0 {
			t.Fatal("dismissal wrote a prompt")
		}
		if text, err := c.Line(t.Context(), "", 12, false, nil); err != nil || text != "next" {
			t.Fatalf("%q affected the next screen: %q %v", input, text, err)
		}
	}
	if err := screenInput("\x1b").WaitForDismissal(t.Context(), nil); err != nil {
		t.Fatalf("bare Escape: %v", err)
	}
	if err := screenInput("\x1b[<0;60;10m").WaitForDismissal(t.Context(), nil); !errors.Is(err, io.EOF) {
		t.Fatalf("mouse release should not dismiss the screen: %v", err)
	}
}

func TestScreenDismissalRepaintsAtNewSize(t *testing.T) {
	c := screenInput("q")
	size := NewResizeState(c.Profile)
	c.Resize = size.Source()
	size.Update(Profile{Cols: 176, Rows: 53})
	var drawn Profile
	if err := c.WaitForDismissal(t.Context(), func() error {
		drawn = c.Profile
		return nil
	}); err != nil || drawn != size.Current() {
		t.Fatalf("resize drew %v: %v", drawn, err)
	}
}

func TestScreenContinuationPreservesFullCanvas(t *testing.T) {
	for _, input := range []string{"\r", "Q\r", "\x1b", "\x1b[A\r"} {
		c := screenInput(input)
		out := c.Out.(*bytes.Buffer)
		out.WriteString("\x1b[25;1HFULL LAST ROW")
		e := c.ContinueScreen(context.Background())
		if input == "Q\r" || input == "\x1b" {
			if !errors.Is(e, ErrCancelled) {
				t.Fatal(input, e)
			}
		} else if e != nil {
			t.Fatal(input, e)
		}
		if out.String() != "\x1b[25;1HFULL LAST ROW" {
			t.Fatal("screen acknowledgement changed artwork", out.String())
		}
	}
}
func TestScreenContinuationSharesCRLFAndPendingInputWithEditor(t *testing.T) {
	c := screenInput("before\r\n\r\nafter\r")
	if value, e := c.Line(context.Background(), "", 12, false, nil); e != nil || value != "before" {
		t.Fatal(value, e)
	}
	if e := c.ContinueScreen(context.Background()); e != nil {
		t.Fatal(e)
	}
	if value, e := c.Line(context.Background(), "", 12, false, nil); e != nil || value != "after" {
		t.Fatal(value, e)
	}
	c = screenInput("\x1bA\r")
	if e := c.ContinueScreen(context.Background()); !errors.Is(e, ErrCancelled) {
		t.Fatal(e)
	}
	if value, e := c.Line(context.Background(), "", 12, false, nil); e != nil || value != "A" {
		t.Fatal("lost post-Escape input", value, e)
	}
}
func TestScreenContinuationBoundsControlsAndHonorsCancellation(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  error
	}{{"\x1b[" + strings.Repeat("1", 65) + "A", ErrControlSequence}, {"\x1b[", ErrControlSequence}, {"\x03", ErrInterrupted}, {"\x04", io.EOF}, {"", io.EOF}} {
		c := screenInput(tc.input)
		if e := c.ContinueScreen(context.Background()); !errors.Is(e, tc.want) {
			t.Fatal(tc.input, e)
		}
		if c.Out.(*bytes.Buffer).Len() != 0 {
			t.Fatal("control wait wrote screen bytes")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if e := screenInput("\r").ContinueScreen(ctx); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
