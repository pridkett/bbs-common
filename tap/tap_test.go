package tap

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func TestCapabilityValidAndEnabled(t *testing.T) {
	for _, tc := range []struct {
		c              *Capability
		valid, enabled bool
	}{
		{nil, false, false},
		{&Capability{Profile: ClipProfile, Formats: []string{Opus, PCM}}, true, true},
		{&Capability{Profile: ClipProfile, Formats: []string{PCM, PCM}}, false, true},
		{&Capability{Profile: ClipProfile, Formats: []string{"mp3"}}, false, false},
		{&Capability{Profile: "other", Formats: []string{Opus}}, false, false},
	} {
		if tc.c.Valid() != tc.valid || tc.c.Enabled() != tc.enabled {
			t.Errorf("%+v: Valid %v Enabled %v", tc.c, tc.c.Valid(), tc.c.Enabled())
		}
	}
}

func TestClipValid(t *testing.T) {
	pcm := Clip{Format: PCM, SampleRate: 48000, Channels: 2, Data: make([]byte, 400)}
	if !pcm.Valid() {
		t.Fatal("short stereo PCM should be valid")
	}
	pcm.Data = pcm.Data[:3]
	if pcm.Valid() {
		t.Fatal("a partial PCM frame should be invalid")
	}
	if (Clip{Format: Opus, SampleRate: 44100, Channels: 1, Data: []byte{1}}).Valid() {
		t.Fatal("Opus must use 48000 Hz")
	}
}

func TestUploadChunksAndScannerSkipsCues(t *testing.T) {
	clip := Clip{Format: Opus, SampleRate: 48000, Channels: 1, Data: bytes.Repeat([]byte{7}, ChunkBytes+10)}
	out := Upload(42, clip)
	if strings.Count(out, "\x1b_A") != 2 || !strings.Contains(out, "i=42,s=ogg/opus,r=48000,c=1,P=0,m=1") ||
		!strings.Contains(out, "a=t,i=42,m=0,q=2;") {
		t.Fatalf("unexpected upload framing: %.120q", out)
	}
	stream := "hi" + out + Play(42) + "\x1b_Gi=1;OK\x1b\\" + Delete(42) + "!"
	var scan Scanner
	var display strings.Builder
	for i := 0; i < len(stream); i++ {
		if !scan.Step(stream[i]) {
			display.WriteByte(stream[i])
		}
	}
	if got := display.String(); got != "hi\x1b_A\x1b_A\x1b_A\x1b_Gi=1;OK\x1b\\\x1b_A!" {
		t.Fatalf("display bytes = %q", got)
	}
}

func TestParseQueryReply(t *testing.T) {
	for _, tt := range []struct {
		reply   string
		ok      bool
		formats []string
		mix     bool
	}{
		{"OK;V=1,r=44100|48000,c=1|2,s=raw/s16le|ogg/opus,x=rg-mix-1", true, []string{Opus, PCM}, true},
		{"OK;V=1,r=44100|48000,c=1|2", true, []string{PCM}, false},
		{"OK;V=1,s=raw/f32le", false, nil, false},
		{"EINVAL", false, nil, false},
	} {
		c, ok := ParseQueryReply(tt.reply)
		if ok != tt.ok {
			t.Fatalf("%q: ok = %t", tt.reply, ok)
		}
		if !ok {
			continue
		}
		if !slices.Equal(c.Formats, tt.formats) || c.Mix() != tt.mix {
			t.Fatalf("%q: got %+v", tt.reply, c)
		}
	}
}
