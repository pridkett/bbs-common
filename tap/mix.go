package tap

import (
	"fmt"
	"strings"
	"time"
)

// MixExtension names Afterbaud's extension to the clip profile. TAP v1 plays
// one stream at a time, so background music would stop whenever an effect
// played. With this extension a terminal keeps two buses, effects and music,
// and the one-stream rule applies within each bus. It also accepts TAP v1's
// playback keys on a=p (p=1/2/3, v, L, k=0) and two keys of its own:
//
//   - b on the first a=t chunk: 0 effects (the default) or 1 music. Music
//     clips may be up to MaxMusicBytes and MaxMusicSeconds long.
//   - F on a=p: a fade in or out over that many milliseconds, at most
//     MaxFade. Starting a stream on a bus fades out the one it replaces.
//
// A host advertises it out of band, as it does the profile, and a caller can
// switch it off during a call (for example a Music setting).
const MixExtension = "rg-mix-1"

const (
	// MaxMusicBytes is the largest music clip a terminal is asked to retain.
	MaxMusicBytes = 1 << 20
	// MaxMusicSeconds is the longest music clip, in seconds. Three minutes
	// of stereo Ogg Opus at 48 kbps fits MaxMusicBytes, and decodes to
	// about 66 MiB on the terminal.
	MaxMusicSeconds = 180
	// MaxFade is the longest fade.
	MaxFade = 10 * time.Second
	// Forever loops a stream until it is stopped (TAP's L=4294967295).
	Forever = -1
)

// Bus is a mix extension bus.
type Bus uint8

const (
	// Effects is the default bus: short cues.
	Effects Bus = iota
	// Music is the background bus.
	Music
)

// PlayOptions control a playback with the mix extension.
type PlayOptions struct {
	// Volume is 1–100; 0 means 100.
	Volume int
	// Loops is how many extra times to play; Forever loops until stopped.
	Loops int
	// Fade fades the stream in, and the stream it replaces out.
	Fade time.Duration
}

// UploadTo transmits clip as cue id on bus without playing it. Use it only
// when the caller negotiated the mix extension; Upload works for both.
func UploadTo(id uint32, clip Clip, bus Bus) string {
	if bus == Effects {
		return Upload(id, clip)
	}
	return upload(id, clip, fmt.Sprintf(",b=%d", bus))
}

// ValidMusic reports whether clip fits the mix extension's music bus.
func (c Clip) ValidMusic() bool {
	if c.Format != Opus || c.SampleRate != 48000 || c.Channels < 1 || c.Channels > 2 ||
		len(c.Data) == 0 || len(c.Data) > MaxMusicBytes {
		return false
	}
	return true
}

// PlayWith restarts cue id from the beginning with the mix extension's
// playback keys.
func PlayWith(id uint32, o PlayOptions) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\x1b_Aa=p,i=%d,p=1,k=0", id)
	if o.Volume > 0 && o.Volume < 100 {
		fmt.Fprintf(&b, ",v=%d", o.Volume)
	}
	switch {
	case o.Loops == Forever:
		b.WriteString(",L=4294967295")
	case o.Loops > 0:
		fmt.Fprintf(&b, ",L=%d", o.Loops)
	}
	b.WriteString(fade(o.Fade))
	b.WriteString(",q=2\x1b\\")
	return b.String()
}

// Stop stops cue id and rewinds it, fading out first if fade > 0. It needs
// the mix extension.
func Stop(id uint32, fadeOut time.Duration) string {
	return fmt.Sprintf("\x1b_Aa=p,i=%d,p=3%s,q=2\x1b\\", id, fade(fadeOut))
}

// Pause pauses cue id, fading out first if fade > 0; PlayWith restarts it.
// It needs the mix extension.
func Pause(id uint32, fadeOut time.Duration) string {
	return fmt.Sprintf("\x1b_Aa=p,i=%d,p=2%s,q=2\x1b\\", id, fade(fadeOut))
}

func fade(d time.Duration) string {
	ms := min(d, MaxFade).Milliseconds()
	if ms <= 0 {
		return ""
	}
	return fmt.Sprintf(",F=%d", ms)
}
