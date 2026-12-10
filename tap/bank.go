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

// Bank tracks which sounds a terminal holds and which music is playing, so
// each clip is uploaded once per connection. Reset it whenever the terminal's
// audio state is reset. The zero value is ready; a Bank is not safe for
// concurrent use.
type Bank struct {
	ids     map[soundKey]uint32
	music   string
	musicID uint32
}

// Reset forgets every upload and the playing music.
func (b *Bank) Reset() { *b = Bank{} }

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
	id, loaded := b.ids[k]
	if !loaded {
		id = b.newID()
		if b.ids == nil {
			b.ids = map[soundKey]uint32{}
		}
		b.ids[k] = id
		if mix {
			out.WriteString(UploadTo(id, s.Clip, s.Bus))
		} else {
			out.WriteString(Upload(id, s.Clip))
		}
	}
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
		for _, other := range b.ids {
			used = used || other == id
		}
		if !used {
			return id
		}
	}
}
