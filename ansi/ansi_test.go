package ansi

import (
	"strings"
	"testing"
)

func TestAttribute(t *testing.T) {
	if got := Attribute(142); got != "\x1b[0;93;40;5m" {
		t.Fatalf("Attribute(142) = %q", got)
	}
	if Color(17) != "\x1b[44m" || Color(30) != "" {
		t.Fatal("Color")
	}
}

func TestStripping(t *testing.T) {
	if got := StripSequences("\x1b[31mred\x1b[2J\x1b[4;8H\x1b]0;title\a!\x1b7\r\n"); got != "red!\r\n" {
		t.Fatalf("StripSequences = %q", got)
	}
	if got := StripColors("\x1b[1;31mred\x1b[2J"); got != "red\x1b[2J" {
		t.Fatalf("StripColors = %q", got)
	}
	if got := Plain("hello\x1b[2J\r\n|12\x07"); strings.ContainsAny(got, "\x1b\r\n\x07") || !strings.Contains(got, "|12") {
		t.Fatalf("Plain = %q", got)
	}
}
