package doorctx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/pridkett/bbs-common/kitty"
	"github.com/pridkett/bbs-common/tap"
)

func TestLoadInlineContext(t *testing.T) {
	in := Context{Version: 1, BoardID: "b", PlayerID: 7, Alias: "Ace", BaudRate: 2400, KittyGraphics: true,
		KittyFrames: kitty.FrameCapabilities{Edit: true},
		Audio:       &tap.Capability{Profile: tap.ClipProfile, Formats: []string{tap.Opus}}}
	data, _ := json.Marshal(in)
	t.Setenv(EnvJSON, string(data))
	t.Setenv(EnvKittyGraphics, "0")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.BaudRate != 2400 || c.KittyGraphics || c.KittyFrames.Edit || c.Terminal.Cols != 80 || c.PlayerKey() != "b:7" || !c.Audio.Enabled() {
		t.Fatalf("context = %+v", c)
	}
	if !Hosted() {
		t.Fatal("inline context is hosted")
	}
}

func TestLoadContextFileAndErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ctx.json")
	if err := os.WriteFile(path, []byte(`{"version":2,"alias":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvFile, path)
	if _, err := Load(); err == nil {
		t.Fatal("version 2 accepted")
	}
	if _, err := Parse([]byte(`{"version":1}`)); err == nil {
		t.Fatal("missing alias accepted")
	}
}

func TestLoadLocal(t *testing.T) {
	t.Setenv(EnvLocalAlias, "Pat")
	t.Setenv(EnvLocalMinutes, "5")
	t.Setenv(EnvLocalBaud, "-9")
	c, err := Load()
	if err != nil || c.Alias != "Pat" || c.SecondsLeft != 300 || c.BaudRate != 0 || c.Security != 255 || Hosted() {
		t.Fatalf("local = %+v, %v", c, err)
	}
}

func TestParseKeepsKittyFrames(t *testing.T) {
	c, err := Parse([]byte(`{"version":1,"alias":"x","kitty_graphics":true,"kitty_frames":{"edit":true,"animate":true}}`))
	if err != nil || !c.KittyFrames.Edit || !c.KittyFrames.Animate {
		t.Fatalf("context = %+v, %v", c, err)
	}
	if data, _ := json.Marshal(Context{Version: 1, Alias: "x"}); string(data) != `{"version":1,"player_id":0,"alias":"x","node":0,"security":0,"seconds_left":0,"terminal":{"cols":0,"rows":0}}` {
		t.Fatalf("an unset capability was encoded: %s", data)
	}
}

func TestAfterbaudLaunchOverridesLegacyValues(t *testing.T) {
	t.Setenv(EnvJSON, "invalid")
	t.Setenv("AFTERBAUD_CONTEXT_JSON", "{\"version\":1,\"alias\":\"Ada\"}")
	t.Setenv("AFTERBAUD_KITTY_GRAPHICS", "1")
	c, err := Load()
	if err != nil || !Hosted() || c.Alias != "Ada" || !c.KittyGraphics {
		t.Fatalf("launch = %+v, %v", c, err)
	}
}
