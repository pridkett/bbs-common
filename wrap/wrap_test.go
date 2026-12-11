package wrap

import (
	"reflect"
	"strings"
	"testing"
)

func TestTextBreaksOnWords(t *testing.T) {
	text := "Renegade checks whether your terminal supports Kitty images once you enable them."
	got := Text(text, 72)
	want := []string{"Renegade checks whether your terminal supports Kitty images once you", "enable them."}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Text = %q", got)
	}
	for _, line := range Text(text, 20) {
		if Width(line) > 20 || strings.HasPrefix(line, " ") || strings.HasSuffix(line, " ") {
			t.Fatalf("bad line %q", line)
		}
	}
}

func TestTextKeepsParagraphsAndIndentation(t *testing.T) {
	got := Text("one two\r\n\n  indented line here", 10)
	want := []string{"one two", "", "  indented", "line here"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Text = %q", got)
	}
}

func TestTextSplitsLongWords(t *testing.T) {
	got := Text("see abcdefghijklmnop now", 6)
	want := []string{"see", "abcdef", "ghijkl", "mnop", "now"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Text = %q", got)
	}
}

func TestTextMeasuresDisplayWidth(t *testing.T) {
	got := Text("漢字漢字 ░▒▓█ é", 8)
	want := []string{"漢字漢字", "░▒▓█ é"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Text = %q", got)
	}
}

func TestTextIgnoresAndCarriesANSI(t *testing.T) {
	red, reset := "\x1b[1;31m", "\x1b[0m"
	got := Text("plain "+red+"red words here"+reset+" after", 12)
	want := []string{"plain " + red + "red", red + "words here" + reset, "after"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Text = %q", got)
	}
	if Width(got[1]) != 10 {
		t.Fatalf("Width(%q) = %d", got[1], Width(got[1]))
	}
	if got := Text("\x1b]0;title\a"+"hi", 5); !reflect.DeepEqual(got, []string{"\x1b]0;title\ahi"}) {
		t.Fatalf("OSC = %q", got)
	}
}

func TestCP437(t *testing.T) {
	got := CP437([]byte("\xda\xc4\xc4\xbf box \xb0\xb1\xb2"), 8)
	if len(got) != 2 || string(got[0]) != "\xda\xc4\xc4\xbf box" || string(got[1]) != "\xb0\xb1\xb2" {
		t.Fatalf("CP437 = %q", got)
	}
}

func TestMeasureWrapsByGivenWidths(t *testing.T) {
	// Every letter is 10 units and a space 4, as a proportional font might be.
	width := func(r rune) int {
		if r == ' ' {
			return 4
		}
		return 10
	}
	got := Measure("ab cd ef", 64, width)
	if len(got) != 2 || got[0] != "ab cd" || got[1] != "ef" {
		t.Fatalf("Measure = %q", got)
	}
	if got := Measure("abcdefgh", 35, width); len(got) != 3 || got[0] != "abc" {
		t.Fatalf("long word = %q", got)
	}
}
