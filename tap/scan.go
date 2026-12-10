package tap

// Scanner follows audio APC sequences ("ESC _ A" … "ESC \") across writes,
// one byte at a time. Pacers use it to let sound cues through without
// charging them line time. The zero value starts outside any sequence.
type Scanner uint8

const (
	scanText Scanner = iota
	scanEscape
	scanAPC
	scanAudio
	scanAudioEscape
)

// Step consumes one byte and reports whether it belongs to an audio cue. The
// introducer "ESC _ A" itself is reported as ordinary output; the payload and
// the string terminator are reported as audio.
func (s *Scanner) Step(c byte) bool {
	switch *s {
	case scanAudio, scanAudioEscape:
		switch {
		case *s == scanAudioEscape && c == '\\':
			*s = scanText
		case c == 0x1b:
			*s = scanAudioEscape
		default:
			*s = scanAudio
		}
		return true
	case scanEscape:
		*s = scanText
		if c == '_' {
			*s = scanAPC
		}
	case scanAPC:
		*s = scanText
		if c == 'A' {
			*s = scanAudio
		}
	}
	if *s == scanText && c == 0x1b {
		*s = scanEscape
	}
	return false
}
