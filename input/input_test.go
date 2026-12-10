package input

import (
	"testing"
	"unicode"
)

func TestCSIKey(t *testing.T) {
	for seq, want := range map[string]Key{"A": KeyUp, "5~": KeyPgUp, "Z": KeyBackTab, "P": KeyF1, "99~": KeyUnknown} {
		if got := CSIKey(seq); got != want {
			t.Errorf("CSIKey(%q) = %d, want %d", seq, got, want)
		}
	}
	if !Key('q').IsByte() || Key('q').Upper() != 'Q' || KeyUp.IsByte() {
		t.Fatal("byte helpers")
	}
}

func TestSGRMouseKeys(t *testing.T) {
	key := func(seq string) Key {
		t.Helper()
		e, ok := ParseSGRMouse([]byte(seq))
		if !ok {
			return KeyNone
		}
		return e.Key()
	}
	if col, row, wheel, ok := key("[<0;18;12M").Mouse(); !ok || col != 18 || row != 12 || wheel != 0 {
		t.Fatalf("press = %d,%d,%d,%v", col, row, wheel, ok)
	}
	if _, _, wheel, ok := key("[<65;1;1M").Mouse(); !ok || wheel != 1 {
		t.Fatal("wheel down")
	}
	if col, row, ok := key("[<35;4;5M").MouseHover(); !ok || col != 4 || row != 5 {
		t.Fatal("hover")
	}
	if k := key("[<32;4;5M"); !k.IsMouseMotion() {
		t.Fatal("drag")
	}
	if col, _, ok := key("[<0;9;2m").MouseRelease(); !ok || col != 9 {
		t.Fatal("release")
	}
	for _, bad := range []string{"[<2;1;1M", "[<0;0;1M", "[<0;1M", "[<0;a;1M", "[<0;5000;1M"} {
		if k := key(bad); k != KeyNone {
			t.Errorf("%q = %d, want KeyNone", bad, k)
		}
	}
	if e, ok := ParseSGRMouse([]byte("[<32;3;4M")); !ok || !e.Motion || !e.Pressed {
		t.Fatalf("event = %+v", e)
	}
}

func TestKeysCarryRunes(t *testing.T) {
	for _, r := range []rune{'a', 'é', '─', '日', unicode.MaxRune} {
		k := Key(r)
		if !k.IsRune() || k.Rune() != r {
			t.Errorf("Key(%q): IsRune %v Rune %q", r, k.IsRune(), k.Rune())
		}
	}
	for _, k := range []Key{KeyUp, KeyF10, KeyUnknown, KeyNone, MouseKey(0, 3, 4)} {
		if k.IsRune() {
			t.Errorf("key %d reads as a character", k)
		}
	}
	if Key('é').Upper() != Key('É') || Key('q').Upper() != 'Q' || KeyUp.Upper() != KeyUp {
		t.Error("Upper")
	}
}
