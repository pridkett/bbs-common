// Package input decodes what a caller's terminal sends: named keys from
// escape sequences and SGR mouse reports. A Key carries a typed character, a
// named key or a whole mouse event in one comparable value, so programs can
// queue and push back input without side tables.
package input

import "unicode"

// Key is a Unicode character (0 to unicode.MaxRune), a named key (above
// the Unicode range) or a mouse event (negative).
type Key int

// KeyNone is decoded input that produces no key, such as an unsupported
// mouse button or a discarded report.
const KeyNone Key = -1

const (
	KeyBackspace Key = 8
	KeyTab       Key = 9
	KeyEnter     Key = 13
	KeyEsc       Key = 27

	// Named keys sit above every Unicode character.
	KeyUp Key = unicode.MaxRune + 1 + iota
	KeyDown
	KeyRight
	KeyLeft
	KeyHome
	KeyEnd
	KeyInsert
	KeyDelete
	KeyPgUp
	KeyPgDn
	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyBackTab
	KeyUnknown
)

// IsRune reports whether k is a typed character rather than a named key or
// a mouse event.
func (k Key) IsRune() bool { return k >= 0 && k <= unicode.MaxRune }

// Rune returns the character k carries, or -1 when k is
// not a character.
func (k Key) Rune() rune {
	if !k.IsRune() {
		return -1
	}
	return rune(k)
}

// IsByte reports whether k is a character below 0x100.
//
// Deprecated: keys carry Unicode characters; use IsRune. Characters 0x80
// to 0xff are Latin-1, not CP437.
func (k Key) IsByte() bool { return k >= 0 && k < 0x100 }

// Upper folds a character to upper case.
func (k Key) Upper() Key {
	if k >= 'a' && k <= 'z' {
		return k - 32
	}
	if k.IsRune() && k >= 0x80 {
		return Key(unicode.ToUpper(rune(k)))
	}
	return k
}

// CSIKey names the key for the body of a CSI ("ESC [") or SS3 ("ESC O")
// sequence, such as "A" for up or "5~" for page up. It returns KeyUnknown for
// anything else.
func CSIKey(seq string) Key {
	switch seq {
	case "9u":
		return KeyTab
	case "Z", "9;2u":
		return KeyBackTab
	case "13u":
		return KeyEnter
	case "A":
		return KeyUp
	case "B":
		return KeyDown
	case "C":
		return KeyRight
	case "D":
		return KeyLeft
	case "H", "1~", "7~":
		return KeyHome
	case "F", "4~", "8~", "K":
		return KeyEnd
	case "2~":
		return KeyInsert
	case "3~":
		return KeyDelete
	case "5~":
		return KeyPgUp
	case "6~":
		return KeyPgDn
	case "P", "11~":
		return KeyF1
	case "Q", "12~":
		return KeyF2
	case "R", "13~":
		return KeyF3
	case "S", "14~":
		return KeyF4
	case "15~":
		return KeyF5
	case "17~":
		return KeyF6
	case "18~":
		return KeyF7
	case "19~":
		return KeyF8
	case "20~":
		return KeyF9
	case "21~":
		return KeyF10
	}
	return KeyUnknown
}
