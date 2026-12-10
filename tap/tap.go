// Package tap implements the complete-clip profile of the terminal audio
// protocol (TAP): sound cues uploaded and played with APC "ESC _ A" sequences.
// A host negotiates a Capability with the caller's terminal and passes it to
// the program that plays sound.
package tap

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
)

const (
	// ClipProfile is the complete-clip profile name.
	ClipProfile = "tap-clips-1"
	// Opus is an Ogg Opus file at a nominal 48000 Hz.
	Opus = "ogg/opus"
	// PCM is interleaved signed 16-bit little-endian samples.
	PCM = "raw/s16le"

	// ChunkBytes is the most clip data carried by one upload sequence.
	ChunkBytes = 3072
	// MaxClipBytes is the largest clip a terminal is asked to retain.
	MaxClipBytes = 256 * 1024
)

// Capability describes the caller's supported formats in preference order.
type Capability struct {
	Profile string   `json:"profile"`
	Formats []string `json:"formats"`
}

// Valid reports whether a host may offer c: the clip profile with one or two
// distinct known formats.
func (c *Capability) Valid() bool {
	if c == nil || c.Profile != ClipProfile || len(c.Formats) == 0 || len(c.Formats) > 2 {
		return false
	}
	for i, format := range c.Formats {
		if format != Opus && format != PCM || slices.Contains(c.Formats[:i], format) {
			return false
		}
	}
	return true
}

// Enabled reports whether c negotiated at least one known codec. It is more
// lenient than Valid, for programs that receive a capability from a host.
func (c *Capability) Enabled() bool {
	return c != nil && c.Profile == ClipProfile &&
		(slices.Contains(c.Formats, Opus) || slices.Contains(c.Formats, PCM))
}

// Clip is a complete encoded file or interleaved signed 16-bit little-endian
// PCM. Opus uses a nominal sample rate of 48000.
type Clip struct {
	Format     string
	SampleRate int
	Channels   int
	Data       []byte
}

// Valid reports whether the clip fits the profile's limits. PCM is limited to
// two seconds.
func (c Clip) Valid() bool {
	if len(c.Data) == 0 || len(c.Data) > MaxClipBytes || c.Channels < 1 || c.Channels > 2 {
		return false
	}
	switch c.Format {
	case Opus:
		return c.SampleRate == 48000
	case PCM:
		frameBytes := c.Channels * 2
		return (c.SampleRate == 44100 || c.SampleRate == 48000) &&
			len(c.Data)%frameBytes == 0 && len(c.Data)/frameBytes <= c.SampleRate*2
	}
	return false
}

// Upload returns the sequences that transmit clip as cue id without playing
// it. The terminal replies to none of them.
func Upload(id uint32, clip Clip) string {
	var out strings.Builder
	for offset := 0; offset < len(clip.Data); offset += ChunkBytes {
		end := min(offset+ChunkBytes, len(clip.Data))
		more := 0
		if end < len(clip.Data) {
			more = 1
		}
		var header string
		if offset == 0 {
			header = fmt.Sprintf("a=t,t=d,i=%d,s=%s,r=%d,c=%d,P=0,m=%d,q=2", id, clip.Format, clip.SampleRate, clip.Channels, more)
		} else {
			header = fmt.Sprintf("a=t,i=%d,m=%d,q=2", id, more)
		}
		out.WriteString("\x1b_A" + header + ";" + base64.StdEncoding.EncodeToString(clip.Data[offset:end]) + "\x1b\\")
	}
	return out.String()
}

// Play restarts an uploaded cue from sample zero.
func Play(id uint32) string { return fmt.Sprintf("\x1b_Aa=p,i=%d,p=1,k=0,q=2\x1b\\", id) }

// Delete releases an uploaded cue.
func Delete(id uint32) string { return fmt.Sprintf("\x1b_Aa=d,i=%d,q=2\x1b\\", id) }
