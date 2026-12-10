package terminal

import (
	"strings"
	"testing"
)

func TestBulletinScreenTextPreservesArtworkWithoutTerminalCommands(t *testing.T) {
	for _, text := range []string{"ANSI 界\n┌─┐", "\x1b[2J\x1b[H\x1b[38;2;20;30;40mANSI\x1b[0m", "\x1b7saved\x1b8\x1b[?25l\x1b[?25h", "first\fsecond"} {
		if !ValidScreenText(text, true) {
			t.Fatalf("rejected artwork %q", text)
		}
	}
	for _, text := range []string{"", " \n", "\x1b[31m\x1b[0m", "\x1b]52;c;clipboard\a", "\x1b]0;title\a", "\x1bPcontrol\x1b\\", "\x1b[6nquery", "\x1b[?7lwrap", "\x1b[99999Hhuge", "\x1b[" + strings.Repeat("1;", 40) + "moversized", "\x1b[31", "bell\a", "unicode\u202eoverride", string([]byte{0xff})} {
		if ValidScreenText(text, true) {
			t.Fatalf("accepted command/invalid text %q", text)
		}
	}
	if ValidScreenText("\x1b[31mtext", false) || !ValidScreenText("literal |12 %UN ^1", false) {
		t.Fatal("plain bulletin acquired artwork privileges")
	}
}
