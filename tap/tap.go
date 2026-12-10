// Package tap implements the complete-clip profile of the terminal audio
// protocol (TAP): sound cues uploaded and played with APC "ESC _ A" sequences.
// A host negotiates a Capability with the caller's terminal and passes it to
// the program that plays sound.
//
// MixExtension adds a music bus with loops, volume and fades; Bank uploads
// each sound once per connection; and LoadPack reads a theme's sound pack.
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

// Capability describes the caller's supported formats in preference order,
// and any extensions to the clip profile (see MixExtension).
type Capability struct {
	Profile    string   `json:"profile"`
	Formats    []string `json:"formats"`
	Extensions []string `json:"extensions,omitempty"`
}

// Valid reports whether a host may offer c: the clip profile with one or two
// distinct known formats and only known, distinct extensions.
func (c *Capability) Valid() bool {
	if c == nil || c.Profile != ClipProfile || len(c.Formats) == 0 || len(c.Formats) > 2 || len(c.Extensions) > 1 {
		return false
	}
	for i, format := range c.Formats {
		if format != Opus && format != PCM || slices.Contains(c.Formats[:i], format) {
			return false
		}
	}
	for _, extension := range c.Extensions {
		if extension != MixExtension {
			return false
		}
	}
	return true
}

// Mix reports whether c negotiated the mix extension: two buses, loops,
// volume, pause, stop and fades.
func (c *Capability) Mix() bool {
	return c.Enabled() && slices.Contains(c.Extensions, MixExtension)
}

// Has reports whether c can play format.
func (c *Capability) Has(format string) bool {
	return c.Enabled() && slices.Contains(c.Formats, format)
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
func Upload(id uint32, clip Clip) string { return upload(id, clip, "") }

func upload(id uint32, clip Clip, extra string) string {
	var out strings.Builder
	for offset := 0; offset < len(clip.Data); offset += ChunkBytes {
		end := min(offset+ChunkBytes, len(clip.Data))
		more := 0
		if end < len(clip.Data) {
			more = 1
		}
		var header string
		if offset == 0 {
			header = fmt.Sprintf("a=t,t=d,i=%d,s=%s,r=%d,c=%d,P=0%s,m=%d,q=2", id, clip.Format, clip.SampleRate, clip.Channels, extra, more)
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

// ParseQueryReply turns a terminal's answer to the TAP capability query
// (the text after "a=q;", such as "OK;V=1,r=48000,c=1|2,s=raw/s16le|ogg/opus,x=rg-mix-1")
// into the capability a host may offer, preferring Ogg Opus. It reports false
// when the terminal refused the query or shares no format with this package.
// The draft defaults s to raw/s16le, and an "x" key lists extensions.
func ParseQueryReply(reply string) (*Capability, bool) {
	status, fields, _ := strings.Cut(reply, ";")
	if status != "OK" {
		return nil, false
	}
	formats := []string{PCM}
	var extensions []string
	for _, field := range strings.Split(fields, ",") {
		key, value, _ := strings.Cut(field, "=")
		switch key {
		case "s":
			formats = strings.Split(value, "|")
		case "x":
			extensions = strings.Split(value, "|")
		}
	}
	c := &Capability{Profile: ClipProfile}
	for _, format := range []string{Opus, PCM} {
		if slices.Contains(formats, format) {
			c.Formats = append(c.Formats, format)
		}
	}
	if slices.Contains(extensions, MixExtension) {
		c.Extensions = []string{MixExtension}
	}
	return c, c.Valid()
}
