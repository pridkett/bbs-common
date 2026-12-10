// Package input decodes what a caller's terminal sends: named keys from
// escape sequences and SGR mouse reports. A Key carries an ordinary byte, a
// named key or a whole mouse event in one comparable value, so programs can
// queue and push back input without side tables.
package input

// Key is a byte (0-255), a named key or a mouse event.
type Key int

// KeyNone is decoded input that produces no key, such as an unsupported
// mouse button or a discarded report.
const KeyNone Key = -1

const (
	KeyBackspace Key = 8
	KeyTab       Key = 9
	KeyEnter     Key = 13
	KeyEsc       Key = 27

	KeyUp Key = 0x100 + iota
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

// IsByte reports whether k is an ordinary character.
func (k Key) IsByte() bool { return k >= 0 && k < 0x100 }

// Upper folds ASCII letters to upper case.
func (k Key) Upper() Key {
	if k >= 'a' && k <= 'z' {
		return k - 32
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
