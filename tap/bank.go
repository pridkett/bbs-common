package tap

import (
	"crypto/rand"
	"encoding/binary"
	"strings"
	"time"
)

// Sound is a named clip ready to play.
type Sound struct {
	Name   string
	Clip   Clip
	Bus    Bus
	Volume int  // 1–100; 0 means 100
	Loop   bool // loop until stopped; used on the music bus
}

type soundKey struct {
	bus  Bus
	name string
}

// resident is a sound the terminal holds.
type resident struct {
	id    uint32
	bytes int    // estimated decoded size
	used  uint64 // the bank's clock when it last played
}

// Budget is how much audio a Bank keeps on the terminal at once. TAP sets no
// limit on the number of clips, but a terminal may hold less than a game's
// whole sound pack; the bank deletes the least recently played sounds to
// stay inside its budget, and uploads them again when they next play.
//
// Sizes are decoded sizes, as a terminal holds them: 32-bit float samples,
// so a two-second mono cue at 48 kHz is 384 KiB.
type Budget struct {
	Clips       int // sounds held at once
	EffectBytes int // decoded effects
	MusicBytes  int // decoded music
}

// DefaultBudget fits Afterbaud's browser terminal (128 clips, 32 MiB of
// effects and 160 MiB of music per door) with room to spare, and is far
// inside the 330 MiB TAP asks a full terminal to hold. Its music budget
// holds two full-length stereo tracks, enough to crossfade between them.
var DefaultBudget = Budget{Clips: 64, EffectBytes: 24 << 20, MusicBytes: 144 << 20}

// Bank tracks which sounds a terminal holds and which music is playing, so
// each clip is uploaded once per connection while it stays within Budget.
// Reset it whenever the terminal's audio state is reset. The zero value is
// ready and uses DefaultBudget; a Bank is not safe for concurrent use.
type Bank struct {
	Budget Budget // zero fields use DefaultBudget's

	held    map[soundKey]*resident
	clock   uint64
	music   string
	musicID uint32
}

// Reset forgets every upload and the playing music. The budget is kept.
func (b *Bank) Reset() { *b = Bank{Budget: b.Budget} }

// Held reports how many sounds the bank believes the terminal holds.
func (b *Bank) Held() int { return len(b.held) }

func (b *Bank) budget() Budget {
	d, out := DefaultBudget, b.Budget
	if out.Clips <= 0 {
		out.Clips = d.Clips
	}
	if out.EffectBytes <= 0 {
		out.EffectBytes = d.EffectBytes
	}
	if out.MusicBytes <= 0 {
		out.MusicBytes = d.MusicBytes
	}
	return out
}

// decodedBytes estimates the size a terminal holds for clip: its frames
// at 48 kHz, as 32-bit floats per channel.
func decodedBytes(clip Clip) int {
	var frames int
	switch clip.Format {
	case PCM:
		frames = len(clip.Data) / max(1, 2*clip.Channels)
		if clip.SampleRate > 0 && clip.SampleRate != 48000 {
			frames = frames * 48000 / clip.SampleRate
		}
	default:
		_, length, err := OpusInfo(clip.Data)
		if err != nil {
			// Assume the densest a cue can be: 16 kbit/s Opus.
			length = time.Duration(len(clip.Data)) * 8 * time.Second / 16000
		}
		frames = int(length * 48000 / time.Second)
	}
	return frames * max(1, clip.Channels) * 4
}

// makeRoom deletes the least recently played sounds until one more sound
// of size bytes on bus fits. It never deletes the playing music. It
// returns the delete sequences.
func (b *Bank) makeRoom(bus Bus, bytes int) string {
	budget := b.budget()
	limit := budget.EffectBytes
	if bus == Music {
		limit = budget.MusicBytes
	}
	var out strings.Builder
	for {
		onBus := 0
		for k, r := range b.held {
			if k.bus == bus {
				onBus += r.bytes
			}
		}
		countOver := len(b.held)+1 > budget.Clips
		bytesOver := onBus+bytes > limit
		if !countOver && !bytesOver {
			break
		}
		var victim soundKey
		var oldest *resident
		for k, r := range b.held {
			if k.bus == Music && k.name == b.music || (!countOver && k.bus != bus) {
				continue
			}
			if oldest == nil || r.used < oldest.used {
				victim, oldest = k, r
			}
		}
		if oldest == nil {
			break // nothing may go; upload anyway and let the terminal decide
		}
		delete(b.held, victim)
		out.WriteString(Delete(oldest.id))
	}
	return out.String()
}

// Play returns the sequences that play s on a terminal with capability c: an
// upload the first time, then a play command. Without the mix extension only
// effects play, each once at full volume. Music that is already playing
// continues; other music replaces it, crossfading over fade. Play returns ""
// when c cannot play s.
func (b *Bank) Play(c *Capability, s *Sound, fade time.Duration) string {
	if s == nil || !c.Has(s.Clip.Format) {
		return ""
	}
	mix := c.Mix()
	if !mix {
		b.music, b.musicID = "", 0 // the terminal stops music without the extension
		if s.Bus != Effects {
			return ""
		}
	}
	if s.Bus == Music && b.music == s.Name {
		return ""
	}
	var out strings.Builder
	k := soundKey{s.Bus, s.Name}
	b.clock++
	r, loaded := b.held[k]
	if !loaded {
		size := decodedBytes(s.Clip)
		out.WriteString(b.makeRoom(s.Bus, size))
		r = &resident{id: b.newID(), bytes: size}
		if b.held == nil {
			b.held = map[soundKey]*resident{}
		}
		b.held[k] = r
		if mix {
			out.WriteString(UploadTo(r.id, s.Clip, s.Bus))
		} else {
			out.WriteString(Upload(r.id, s.Clip))
		}
	}
	r.used = b.clock
	id := r.id
	if !mix {
		out.WriteString(Play(id))
		return out.String()
	}
	o := PlayOptions{Volume: s.Volume}
	if s.Bus == Music {
		o.Fade = fade
		if s.Loop {
			o.Loops = Forever
		}
		b.music, b.musicID = s.Name, id
	}
	out.WriteString(PlayWith(id, o))
	return out.String()
}

// StopMusic returns the sequence that fades out the playing music, or "".
func (b *Bank) StopMusic(c *Capability, fade time.Duration) string {
	id := b.musicID
	b.music, b.musicID = "", 0
	if id == 0 || !c.Mix() {
		return ""
	}
	return Stop(id, fade)
}

// Music returns the name of the music the bank last started, or "".
func (b *Bank) Music() string { return b.music }

// newID picks a random nonzero ID no other sound of the bank uses, as TAP
// asks, so a door or another program is unlikely to collide with it.
func (b *Bank) newID() uint32 {
	var buf [4]byte
	for {
		_, _ = rand.Read(buf[:])
		id := binary.LittleEndian.Uint32(buf[:])
		if id == 0 {
			continue
		}
		used := false
		for _, other := range b.held {
			used = used || other.id == id
		}
		if !used {
			return id
		}
	}
}
