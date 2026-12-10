package doorctx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/pridkett/bbs-common/tap"
)

func TestLoadInlineContext(t *testing.T) {
	in := Context{Version: 1, BoardID: "b", PlayerID: 7, Alias: "Ace", BaudRate: 2400, KittyGraphics: true,
		Audio: &tap.Capability{Profile: tap.ClipProfile, Formats: []string{tap.Opus}}}
	data, _ := json.Marshal(in)
	t.Setenv(EnvJSON, string(data))
	t.Setenv(EnvKittyGraphics, "0")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.BaudRate != 2400 || c.KittyGraphics || c.Terminal.Cols != 80 || c.PlayerKey() != "b:7" || !c.Audio.Enabled() {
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
