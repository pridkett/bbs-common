package terminal

import (
	"strings"
	"testing"
)

func TestDOSColorsAndLiteralOutput(t *testing.T) {
	got := Render("|09Blue |12Red ^1scheme %UN %BN %ZZ", RenderContext{Tokens: map[string]string{"UN": "alice|04", "BN": "Renegade"}})
	for _, want := range []string{Attribute(9) + "Blue", Attribute(12) + "Red", "alice|04", "Renegade", "%ZZ"} {
		if !strings.Contains(got, want) {
			t.Errorf("render %q does not contain %q", got, want)
		}
	}
	if strings.Contains(got, "alice\x1b") {
		t.Fatal("expanded user token was reinterpreted as markup")
	}
	if got := Plain("hello\x1b[2J\r\n|12%UN\x07"); strings.ContainsAny(got, "\x1b\r\n\x07") || !strings.Contains(got, "|12%UN") {
		t.Fatalf("unsafe literal = %q", got)
	}
}

func TestCP437PreservesTerminalControls(t *testing.T) {
	got := DecodeCP437([]byte{'\x1b', '[', '2', 'J', 0xda, 0xc4, 0xbf, '\r', '\n', 0xb3})
	if got != "\x1b[2J┌─┐\r\n│" {
		t.Fatalf("CP437 = %q", got)
	}
}

func TestStripANSISequencesRemovesTerminalControls(t *testing.T) {
	got := StripANSISequences("\x1b[31mred\x1b[2J\x1b[4;8H\x1b]0;title\a!\x1b7\r\n")
	if got != "red!\r\n" {
		t.Fatalf("stripped ANSI = %q", got)
	}
}

func TestProfiles(t *testing.T) {
	for _, rows := range []int{25, 43, 50} {
		if _, err := NewProfile(80, rows); err != nil {
			t.Fatal(err)
		}
	}
	for _, size := range [][2]int{{0, 25}, {80, 0}, {10000, 25}, {80, 10000}} {
		if _, err := NewProfile(size[0], size[1]); err == nil {
			t.Fatalf("accepted invalid size %v", size)
		}
	}
}

func TestCaretAttributeSchemes(t *testing.T) {
	for i, attribute := range DefaultScheme {
		s := "^" + string(rune('0'+i)) + "text"
		if got := Render(s, RenderContext{}); got != Attribute(attribute)+"text" {
			t.Fatalf("default ^%d = %q", i, got)
		}
	}
	if got := Render("^6x^8y", RenderContext{}); got != "\x1b[0;97;44mx\x1b[0;93;40;5my" {
		t.Fatalf("background/blink: %q", got)
	}
	if got := Render("^0x^1y", RenderContext{Scheme: map[int]byte{0: 0}}); got != Attribute(0)+"x"+Attribute(7)+"y" {
		t.Fatalf("partial scheme = %q", got)
	}
	if got := Render("^0x|30y|09z", RenderContext{NoColor: true}); got != "xyz" {
		t.Fatalf("no color = %q", got)
	}
}

func FuzzRender(f *testing.F) {
	f.Add("^6hello|12%UN\x1b[2J")
	f.Add("%CL%XY80;99%%UN#99%LF")
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 4096 {
			return
		}
		_ = Render(s, RenderContext{Tokens: map[string]string{"UN": s}})
		_ = RenderScreen(s, RenderContext{Profile: Profile{Cols: 80, Rows: 43}, Tokens: map[string]string{"UN": s}})
		if strings.ContainsRune(Plain(s), '\x1b') {
			t.Fatal("escape leaked")
		}
	})
}
