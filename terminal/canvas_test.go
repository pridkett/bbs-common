package terminal

import (
	"strings"
	"testing"
)

func TestDetectColorProfile(t *testing.T) {
	tests := []struct {
		name, term, colorTerm string
		tty                   bool
		want                  ColorMode
	}{
		{"redirected", "xterm-256color", "truecolor", false, ColorMono},
		{"dumb", "dumb", "", true, ColorMono},
		{"ansi16", "xterm", "", true, ColorANSI16},
		{"ansi256", "screen-256color", "", true, ColorANSI256},
		{"truecolor", "xterm-256color", "24bit", true, ColorTrueColor},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := DetectColorProfile(test.term, test.colorTerm, test.tty).Mode; got != test.want {
				t.Fatalf("mode = %v, want %v", got, test.want)
			}
		})
	}
}

func TestCanvasPanelFieldAndHotkeys(t *testing.T) {
	base := Style{Foreground: RGB(255, 255, 255), Background: RGB(0, 0, 170)}
	canvas, err := NewCanvas(24, 5, ColorProfile{Mode: ColorTrueColor}, base)
	if err != nil {
		t.Fatal(err)
	}
	if err := canvas.Panel(Rect{Width: 24, Height: 5}, "Status", PanelTheme{
		Frame: base, Shadow: Style{Foreground: RGB(0, 0, 85), Background: base.Background},
		Title: Style{Foreground: RGB(85, 255, 85), Background: base.Background},
	}); err != nil {
		t.Fatal(err)
	}
	canvas.Field(1, 1, 20, "Users", "12", base, base, FieldValueRight)
	canvas.Field(1, 2, 20, "Mail", "3", base, base, FieldValueRight)
	canvas.Hotkeys(1, 3, "[Q]uit [S]etup", base, Style{Foreground: RGB(255, 255, 85), Background: base.Background})

	got := canvas.Render()
	plain := StripANSIColors(got)
	if !strings.Contains(plain, "┌─────── Status ───────┐") {
		t.Fatalf("panel title/frame not centered: %q", plain)
	}
	if !strings.Contains(plain, "Users             12") || !strings.Contains(plain, "Mail               3 ") {
		t.Fatalf("field values are not right aligned: %q", plain)
	}
	if !strings.Contains(got, "\x1b[0;38;2;255;255;85;48;2;0;0;170mQ") {
		t.Fatalf("hotkey did not receive its own color: %q", got)
	}
}

func TestCanvasLightbarHighlightsEntireRowAndKey(t *testing.T) {
	normal := Style{Foreground: RGB(170, 170, 170), Background: RGB(0, 0, 0)}
	selected := Style{Foreground: RGB(255, 255, 255), Background: RGB(0, 0, 170)}
	key := Style{Foreground: RGB(255, 255, 85), Background: normal.Background}
	selectedKey := Style{Foreground: RGB(255, 255, 85), Background: selected.Background}
	canvas, err := NewCanvas(20, 2, ColorProfile{Mode: ColorANSI16}, normal)
	if err != nil {
		t.Fatal(err)
	}
	theme := LightbarTheme{Normal: normal, Selected: selected, Hotkey: key, SelectedKey: selectedKey}
	canvas.Lightbar(0, 0, 20, Choice{Key: "A", Label: "Short"}, true, theme)
	canvas.Lightbar(0, 1, 20, Choice{Key: "B", Label: "Other"}, false, theme)
	got := canvas.Render()
	if !strings.Contains(got, "\x1b[0;97;44m") || !strings.Contains(got, "> [") {
		t.Fatalf("selected row lacks its highlight: %q", got)
	}
	if !strings.Contains(got, "\x1b[0;93;44mA") {
		t.Fatalf("selected hotkey lacks its key style: %q", got)
	}
	if !strings.Contains(got, "\x1b[0;93;40mB") {
		t.Fatalf("normal hotkey lacks its key style: %q", got)
	}
}
