package cp437

import "testing"

func TestDecodePreservesTerminalControls(t *testing.T) {
	got := Decode([]byte{'\x1b', '[', '2', 'J', 0xda, 0xc4, 0xbf, '\r', '\n', 0xb3})
	if got != "\x1b[2J┌─┐\r\n│" {
		t.Fatalf("CP437 = %q", got)
	}
}

func TestEncodeRoundTrips(t *testing.T) {
	if got := string(Encode("┌─┐ hi ☃")); got != "\xda\xc4\xbf hi ?" {
		t.Fatalf("Encode = %q", got)
	}
	for c := 0x80; c < 0x100; c++ {
		if b, ok := Byte(Rune(byte(c))); !ok || b != byte(c) {
			t.Fatalf("byte %#x does not round-trip", c)
		}
	}
}
