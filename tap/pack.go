package tap

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
	"time"
)

// PackFile is the manifest at the root of a sound pack.
const PackFile = "sounds.json"

const (
	// MaxPackSounds is the most cues and music tracks a pack may hold. A
	// terminal need not hold them all at once: Bank keeps the recently
	// played ones within its Budget.
	MaxPackSounds = 96
	// MaxPackBytes limits a pack's total file size.
	MaxPackBytes = 16 << 20
	// MaxCueLength is the longest effect cue, as the clip profile allows.
	MaxCueLength = 2 * time.Second
)

// Standard cue names. A pack may define any of them, and others a program
// documents for itself.
const (
	CueMove   = "move"   // the highlight moved
	CueSelect = "select" // a choice ran
	CueBack   = "back"   // a screen was left with Esc
	CueError  = "error"  // an unknown command
	CueLogin  = "login"  // the caller arrived
	CueLogoff = "logoff" // the caller is leaving
)

// NoMusic in a pack's screens map silences music on that screen.
const NoMusic = "none"

// Pack is a validated set of named cues and music tracks, with the music to
// play on each screen. A theme folder holds one in a sounds/ directory:
//
//	{
//	  "version": 1,
//	  "cues":    {"move": {"file": "move.ogg", "volume": 40}},
//	  "music":   {"city": {"file": "city.ogg", "volume": 30}},
//	  "screens": {"default": "city", "m14": "none"}
//	}
//
// Files are complete Ogg Opus files. Cues last at most MaxCueLength; music
// fits MaxMusicBytes and MaxMusicSeconds and loops. "screens" maps a screen
// (menu) ID to a track or NoMusic; "default" covers unlisted screens.
type Pack struct {
	cues, music map[string]*Sound
	screens     map[string]string
}

type packManifest struct {
	Version int                  `json:"version"`
	Cues    map[string]packSound `json:"cues"`
	Music   map[string]packSound `json:"music"`
	Screens map[string]string    `json:"screens"`
}

type packSound struct {
	File   string `json:"file"`
	Volume int    `json:"volume"`
}

var soundName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// LoadPack reads and validates the pack rooted at fsys.
func LoadPack(fsys fs.FS) (*Pack, error) {
	raw, err := fs.ReadFile(fsys, PackFile)
	if err != nil {
		return nil, err
	}
	var m packManifest
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return nil, fmt.Errorf("%s: %w", PackFile, err)
	}
	if m.Version != 1 {
		return nil, fmt.Errorf("%s: unsupported version %d", PackFile, m.Version)
	}
	if len(m.Cues)+len(m.Music) > MaxPackSounds {
		return nil, fmt.Errorf("%s: more than %d sounds", PackFile, MaxPackSounds)
	}
	p := &Pack{cues: map[string]*Sound{}, music: map[string]*Sound{}, screens: map[string]string{}}
	total := 0
	load := func(kind string, name string, entry packSound, bus Bus) (*Sound, error) {
		where := fmt.Sprintf("%s: %s %q", PackFile, kind, name)
		if !soundName.MatchString(name) {
			return nil, fmt.Errorf("%s: names use a-z, 0-9, _ and -", where)
		}
		if entry.Volume < 0 || entry.Volume > 100 {
			return nil, fmt.Errorf("%s: volume must be 0–100", where)
		}
		if !fs.ValidPath(entry.File) || path.Ext(entry.File) != ".ogg" {
			return nil, fmt.Errorf("%s: file must be a .ogg path inside the pack", where)
		}
		data, err := fs.ReadFile(fsys, entry.File)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", where, err)
		}
		if total += len(data); total > MaxPackBytes {
			return nil, fmt.Errorf("%s: pack is larger than %d bytes", PackFile, MaxPackBytes)
		}
		channels, length, err := OpusInfo(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %s: %w", where, entry.File, err)
		}
		s := &Sound{Name: name, Bus: bus, Volume: entry.Volume,
			Clip: Clip{Format: Opus, SampleRate: 48000, Channels: channels, Data: data}}
		switch bus {
		case Effects:
			if !s.Clip.Valid() || length > MaxCueLength {
				return nil, fmt.Errorf("%s: cues are mono or stereo, at most %v and %d bytes", where, MaxCueLength, MaxClipBytes)
			}
		case Music:
			if !s.Clip.ValidMusic() || length > MaxMusicSeconds*time.Second {
				return nil, fmt.Errorf("%s: music is mono or stereo, at most %ds and %d bytes", where, MaxMusicSeconds, MaxMusicBytes)
			}
			s.Loop = true
		}
		return s, nil
	}
	for name, entry := range m.Cues {
		if p.cues[name], err = load("cue", name, entry, Effects); err != nil {
			return nil, err
		}
	}
	for name, entry := range m.Music {
		if p.music[name], err = load("music", name, entry, Music); err != nil {
			return nil, err
		}
	}
	for screen, track := range m.Screens {
		if !soundName.MatchString(screen) {
			return nil, fmt.Errorf("%s: screen %q is not a screen ID", PackFile, screen)
		}
		if _, ok := p.music[track]; !ok && track != NoMusic {
			return nil, fmt.Errorf("%s: screen %q: no music named %q", PackFile, screen, track)
		}
		p.screens[screen] = track
	}
	return p, nil
}

// Cue returns the named cue, or nil. A nil Pack has no sounds.
func (p *Pack) Cue(name string) *Sound {
	if p == nil {
		return nil
	}
	return p.cues[name]
}

// ScreenMusic returns the music for a screen. ok is false when the pack says
// nothing about the screen, so the current music should continue; a nil sound
// with ok true means silence.
func (p *Pack) ScreenMusic(screen string) (s *Sound, ok bool) {
	if p == nil {
		return nil, false
	}
	track, ok := p.screens[screen]
	if !ok {
		track, ok = p.screens["default"]
	}
	if !ok {
		return nil, false
	}
	return p.music[track], true
}

// Empty reports whether the pack holds no sounds.
func (p *Pack) Empty() bool { return p == nil || len(p.cues)+len(p.music) == 0 }
