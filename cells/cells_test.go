package cells

import "testing"

func TestWidth(t *testing.T) {
	for s, want := range map[string]int{
		"":                      0,
		"abc":                   3,
		"╔═╗ █▓▒░ ►✓…":          12,
		"\x1b[1;33mGold\x1b[0m": 4,
		"Café":                  4,
		"é":                    1,
		"日本":                    4,
	} {
		if got := Width(s); got != want {
			t.Errorf("Width(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestTruncate(t *testing.T) {
	for _, c := range []struct {
		s     string
		width int
		tail  string
		want  string
	}{
		{"Production", 20, "…", "Production"},
		{"Production", 6, "…", "Produ…"},
		{"Production", 6, "", "Produc"},
		{"═══════", 3, "", "═══"},
		{"\x1b[31mRedder\x1b[0m", 4, "»", "\x1b[31mRed»\x1b[0m"},
		{"日本語", 3, "", "日"},
		{"abc", 0, "…", ""},
		{"abcdef", 1, "……", "a"},
	} {
		if got := Truncate(c.s, c.width, c.tail); got != c.want {
			t.Errorf("Truncate(%q, %d, %q) = %q, want %q", c.s, c.width, c.tail, got, c.want)
		}
	}
}

func TestPadding(t *testing.T) {
	if got := PadRight("╡ A", 5); got != "╡ A  " {
		t.Errorf("PadRight = %q", got)
	}
	if got := PadLeft("é", 3); got != "  é" {
		t.Errorf("PadLeft = %q", got)
	}
	if got := Center("ab", 5); got != " ab  " {
		t.Errorf("Center = %q", got)
	}
	if got := Fit("Ωmega point", 5); got != "Ωmega" {
		t.Errorf("Fit = %q", got)
	}
	if got := Fit("Ω", 3); got != "Ω  " {
		t.Errorf("Fit short = %q", got)
	}
}
