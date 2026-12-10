package terminal

import (
	"context"
	"strings"
	"testing"
)

func TestDialogWrapsMessageAndReturnsChoice(t *testing.T) {
	c, out := selector(t, "Y", 25)
	message := "Renegade checks whether your terminal supports Kitty images once you enable them."
	ok, err := c.Confirm(context.Background(), "Kitty graphics", message, "Enable", nil)
	if err != nil || !ok {
		t.Fatalf("Confirm = %v, %v", ok, err)
	}
	text := StripANSISequences(out.String())
	if !strings.Contains(text, "once you") || !strings.Contains(text, "enable them.") || strings.Contains(text, "ena\n") {
		t.Fatalf("dialog text = %q", text)
	}
	if !strings.Contains(text, "Kitty graphics") || !strings.Contains(text, "Enable") {
		t.Fatal("dialog lacks its title or action")
	}
}

func TestDialogEscapeAndLineFallback(t *testing.T) {
	c, _ := selector(t, "\x1b", 25)
	if ok, err := c.Confirm(context.Background(), "Delete", "Really?", "Delete", nil); err != nil || ok {
		t.Fatalf("Escape = %v, %v", ok, err)
	}
	c, out := selector(t, "y", 25)
	c.NoANSI = true
	if ok, err := c.Confirm(context.Background(), "Delete", "Really?", "Delete", nil); err != nil || !ok {
		t.Fatalf("line Confirm = %v, %v", ok, err)
	}
	if strings.Contains(out.String(), "\x1b[") || !strings.Contains(out.String(), "[Y] Delete") {
		t.Fatalf("line dialog = %q", out.String())
	}
	c, _ = selector(t, "\r", 25)
	if err := c.Alert(context.Background(), "Saved", "Your settings were saved.", nil); err != nil {
		t.Fatal(err)
	}
}
