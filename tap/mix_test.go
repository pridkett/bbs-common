package tap

import (
	"encoding/binary"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// oggOpus builds a structurally valid Ogg Opus file of the given length. The
// audio packets are filler: OpusInfo reads only the pages.
func oggOpus(channels int, length time.Duration, filler int) []byte {
	page := func(flags byte, granule uint64, seq uint32, body []byte) []byte {
		h := make([]byte, 27)
		copy(h, "OggS")
		h[5] = flags
		binary.LittleEndian.PutUint64(h[6:], granule)
		binary.LittleEndian.PutUint32(h[14:], 7)
		binary.LittleEndian.PutUint32(h[18:], seq)
		var lacing []byte
		n := len(body)
		for ; n >= 255; n -= 255 {
			lacing = append(lacing, 255)
		}
		lacing = append(lacing, byte(n))
		h[26] = byte(len(lacing))
		return append(append(h, lacing...), body...)
	}
	head := []byte("OpusHead\x01")
	head = append(head, byte(channels), 56, 1, 0x80, 0xbb, 0, 0, 0, 0, 0)
	out := page(2, 0, 0, head)
	out = append(out, page(0, 0, 1, []byte("OpusTags\x00\x00\x00\x00\x00\x00\x00\x00"))...)
	out = append(out, page(4, 312+uint64(length*48000/time.Second), 2, make([]byte, min(filler, 250)))...)
	return out
}

func TestOpusInfo(t *testing.T) {
	channels, length, err := OpusInfo(oggOpus(2, 1500*time.Millisecond, 10))
	if err != nil || channels != 2 || length != 1500*time.Millisecond {
		t.Fatalf("OpusInfo = %d, %v, %v", channels, length, err)
	}
	if _, _, err := OpusInfo([]byte("RIFF....WAVE")); err == nil {
		t.Fatal("a WAV file passed")
	}
	whole := oggOpus(1, time.Second, 10)
	if _, _, err := OpusInfo(whole[:len(whole)-5]); err == nil {
		t.Fatal("a truncated file passed")
	}
}

func TestCapabilityMixExtension(t *testing.T) {
	c := &Capability{Profile: ClipProfile, Formats: []string{Opus}, Extensions: []string{MixExtension}}
	if !c.Valid() || !c.Mix() {
		t.Fatal("mix capability should be valid")
	}
	c.Extensions = []string{"other"}
	if c.Valid() || c.Mix() {
		t.Fatal("an unknown extension should be invalid")
	}
}

func TestPlayCommands(t *testing.T) {
	if got := PlayWith(9, PlayOptions{Volume: 40, Loops: Forever, Fade: 1500 * time.Millisecond}); got != "\x1b_Aa=p,i=9,p=1,k=0,v=40,L=4294967295,F=1500,q=2\x1b\\" {
		t.Fatalf("PlayWith = %q", got)
	}
	if got := PlayWith(9, PlayOptions{}); got != Play(9) {
		t.Fatalf("plain PlayWith = %q, want %q", got, Play(9))
	}
	if got := Stop(9, time.Minute); got != "\x1b_Aa=p,i=9,p=3,F=10000,q=2\x1b\\" {
		t.Fatalf("Stop = %q", got)
	}
	if got := Pause(9, 0); got != "\x1b_Aa=p,i=9,p=2,q=2\x1b\\" {
		t.Fatalf("Pause = %q", got)
	}
	clip := Clip{Format: Opus, SampleRate: 48000, Channels: 2, Data: []byte{1, 2, 3}}
	if got := UploadTo(9, clip, Music); !strings.Contains(got, ",P=0,b=1,m=0,q=2;") {
		t.Fatalf("UploadTo = %q", got)
	}
}

func TestBankUploadsOnceAndCrossfadesMusic(t *testing.T) {
	clip := Clip{Format: Opus, SampleRate: 48000, Channels: 1, Data: []byte{1, 2, 3}}
	beep := &Sound{Name: "beep", Clip: clip, Volume: 50}
	city := &Sound{Name: "city", Clip: clip, Bus: Music, Loop: true}
	rain := &Sound{Name: "rain", Clip: clip, Bus: Music, Loop: true}
	mix := &Capability{Profile: ClipProfile, Formats: []string{Opus}, Extensions: []string{MixExtension}}
	var b Bank

	first := b.Play(mix, beep, 0)
	if strings.Count(first, "a=t,") != 1 || !strings.Contains(first, ",v=50,") {
		t.Fatalf("first play = %q", first)
	}
	if again := b.Play(mix, beep, 0); strings.Contains(again, "a=t,") || !strings.Contains(again, "a=p,") {
		t.Fatalf("second play uploaded again: %q", again)
	}
	music := b.Play(mix, city, time.Second)
	if !strings.Contains(music, "b=1") || !strings.Contains(music, "L=4294967295,F=1000") || b.Music() != "city" {
		t.Fatalf("music = %q", music)
	}
	if same := b.Play(mix, city, time.Second); same != "" {
		t.Fatalf("playing music restarted: %q", same)
	}
	if next := b.Play(mix, rain, time.Second); !strings.Contains(next, "F=1000") || b.Music() != "rain" {
		t.Fatalf("next music = %q", next)
	}
	if stop := b.StopMusic(mix, time.Second); !strings.Contains(stop, "p=3,F=1000") || b.Music() != "" {
		t.Fatalf("stop = %q", stop)
	}

	clips := &Capability{Profile: ClipProfile, Formats: []string{Opus}}
	if got := b.Play(clips, city, 0); got != "" {
		t.Fatalf("music without the extension = %q", got)
	}
	if got := b.Play(clips, beep, 0); got != Play(b.held[soundKey{Effects, "beep"}].id) {
		t.Fatalf("clip-profile play = %q", got)
	}
	pcmOnly := &Capability{Profile: ClipProfile, Formats: []string{PCM}}
	if got := b.Play(pcmOnly, beep, 0); got != "" {
		t.Fatalf("Opus cue on a PCM-only terminal = %q", got)
	}
	b.Reset()
	if got := b.Play(mix, beep, 0); !strings.Contains(got, "a=t,") {
		t.Fatal("reset bank did not upload again")
	}
}

func TestLoadPack(t *testing.T) {
	manifest := `{"version":1,
		"cues":{"move":{"file":"move.ogg","volume":40}},
		"music":{"city":{"file":"music/city.ogg"}},
		"screens":{"default":"city","m14":"none"}}`
	fsys := fstest.MapFS{
		PackFile:         {Data: []byte(manifest)},
		"move.ogg":       {Data: oggOpus(1, 80*time.Millisecond, 20)},
		"music/city.ogg": {Data: oggOpus(2, 30*time.Second, 200)},
	}
	p, err := LoadPack(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if move := p.Cue(CueMove); move == nil || move.Volume != 40 || move.Bus != Effects {
		t.Fatalf("move = %+v", move)
	}
	if s, ok := p.ScreenMusic("main"); !ok || s == nil || s.Name != "city" || !s.Loop || s.Clip.Channels != 2 {
		t.Fatalf("main music = %+v, %v", s, ok)
	}
	if s, ok := p.ScreenMusic("m14"); !ok || s != nil {
		t.Fatal("m14 should be silent")
	}
	var none *Pack
	if none.Cue(CueMove) != nil || !none.Empty() {
		t.Fatal("nil pack should have no sounds")
	}

	for name, change := range map[string]func(fstest.MapFS){
		"long cue": func(f fstest.MapFS) { f["move.ogg"] = &fstest.MapFile{Data: oggOpus(1, 3*time.Second, 20)} },
		"not opus": func(f fstest.MapFS) { f["move.ogg"] = &fstest.MapFile{Data: []byte("RIFF")} },
		"unknown track": func(f fstest.MapFS) {
			f[PackFile] = &fstest.MapFile{Data: []byte(strings.Replace(manifest, `"m14":"none"`, `"m14":"rain"`, 1))}
		},
		"escape": func(f fstest.MapFS) {
			f[PackFile] = &fstest.MapFile{Data: []byte(strings.Replace(manifest, "move.ogg", "../move.ogg", 1))}
		},
		"long music": func(f fstest.MapFS) { f["music/city.ogg"] = &fstest.MapFile{Data: oggOpus(2, (MaxMusicSeconds+1)*time.Second, 20)} },
	} {
		broken := fstest.MapFS{}
		for k, v := range fsys {
			broken[k] = v
		}
		change(broken)
		if _, err := LoadPack(broken); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

func TestBankEvictsLeastRecentlyPlayed(t *testing.T) {
	mix := &Capability{Profile: ClipProfile, Formats: []string{Opus}, Extensions: []string{MixExtension}}
	cue := func(name string) *Sound {
		return &Sound{Name: name, Clip: Clip{Format: Opus, SampleRate: 48000, Channels: 1, Data: oggOpus(1, time.Second, 20)}}
	}
	song := func(name string) *Sound {
		return &Sound{Name: name, Bus: Music, Loop: true, Clip: Clip{Format: Opus, SampleRate: 48000, Channels: 2, Data: oggOpus(2, 30*time.Second, 20)}}
	}
	if got := decodedBytes(cue("a").Clip); got != 48000*4 {
		t.Fatalf("decoded size of a one-second mono cue = %d", got)
	}

	// Count limit: the oldest sound goes, and comes back on its next play.
	b := &Bank{Budget: Budget{Clips: 3}}
	idOf := func(name string, bus Bus) uint32 { return b.held[soundKey{bus, name}].id }
	b.Play(mix, song("city"), 0)
	b.Play(mix, cue("a"), 0)
	b.Play(mix, cue("b"), 0)
	b.Play(mix, cue("a"), 0) // a is now newer than b
	oldB := idOf("b", Effects)
	got := b.Play(mix, cue("c"), 0)
	if !strings.HasPrefix(got, Delete(oldB)) || b.Held() != 3 {
		t.Fatalf("fourth sound did not evict b first: %q, held %d", got, b.Held())
	}
	if _, ok := b.held[soundKey{Music, "city"}]; !ok {
		t.Fatal("the playing music was evicted")
	}
	if again := b.Play(mix, cue("b"), 0); !strings.Contains(again, "a=t,") {
		t.Fatal("an evicted sound was not uploaded again")
	}

	// Byte limit: only sounds on the same bus make room.
	b = &Bank{Budget: Budget{EffectBytes: 2 * 48000 * 4, MusicBytes: 30 * 48000 * 2 * 4}}
	b.Play(mix, song("city"), 0)
	b.Play(mix, cue("a"), 0)
	b.Play(mix, cue("b"), 0)
	if got := b.Play(mix, cue("c"), 0); !strings.HasPrefix(got, "\x1b_Aa=d,") || b.Held() != 3 {
		t.Fatalf("third cue over the effects budget: %q, held %d", got, b.Held())
	}
	if _, ok := b.held[soundKey{Effects, "a"}]; ok {
		t.Fatal("the oldest cue stayed past the effects budget")
	}
	// The playing music stays even when a second track would not fit;
	// the terminal decides.
	if got := b.Play(mix, song("rain"), 0); strings.Contains(got, "a=d,") {
		t.Fatalf("playing music was deleted for the next track: %q", got)
	}
	// Once rain plays, city is the old track and makes room for a third.
	if got := b.Play(mix, song("dusk"), 0); !strings.HasPrefix(got, "\x1b_Aa=d,") {
		t.Fatalf("old music was not evicted: %q", got)
	}

	// Reset keeps the budget.
	b.Reset()
	if b.Budget.EffectBytes != 2*48000*4 || b.Held() != 0 {
		t.Fatal("reset lost the budget or kept sounds")
	}
}
