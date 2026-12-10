package lightbar

import (
	"testing"

	"github.com/pridkett/bbs-common/input"
)

func slots(pattern string) []bool {
	s := make([]bool, len(pattern))
	for i, c := range pattern {
		s[i] = c == 'x'
	}
	return s
}

func TestBarSkipsUnselectableAndWraps(t *testing.T) {
	b := New(slots("-xx-x"), 0)
	if b.Selected != 1 {
		t.Fatalf("initial = %d", b.Selected)
	}
	b.Next()
	b.Next()
	if b.Selected != 4 {
		t.Fatalf("Next over heading = %d", b.Selected)
	}
	b.Next()
	if b.Selected != 4 {
		t.Fatal("without Wrap the bar stays at the end")
	}
	b.Wrap = true
	b.Next()
	if b.Selected != 1 {
		t.Fatalf("wrapped to %d", b.Selected)
	}
	b.Previous()
	if b.Selected != 4 {
		t.Fatalf("wrapped back to %d", b.Selected)
	}
}

func TestBarStartsUnselected(t *testing.T) {
	b := New(slots("xxx"), -1)
	b.Previous()
	if b.Selected != 2 {
		t.Fatalf("Previous from nothing = %d", b.Selected)
	}
	b = New(slots("xxx"), -1)
	b.Next()
	if b.Selected != 0 {
		t.Fatalf("Next from nothing = %d", b.Selected)
	}
}

func TestBarPagesAndColumns(t *testing.T) {
	b := New(slots("xxxxxxxxxx"), 0)
	b.Height, b.Columns = 3, 2 // Pages of six.
	b.Right()
	if b.Selected != 3 {
		t.Fatalf("Right = %d", b.Selected)
	}
	b.Right()
	if b.Selected != 3 {
		t.Fatal("Right past the last column moved")
	}
	b.Left()
	b.PageDown()
	if b.Selected != 6 || b.Page() != 1 {
		t.Fatalf("PageDown = %d page %d", b.Selected, b.Page())
	}
	b.Navigate(input.KeyRight, false)
	if b.Selected != 9 {
		t.Fatalf("Right into short column = %d", b.Selected)
	}
	b.Navigate(input.KeyPgUp, false)
	b.Navigate(input.KeyHome, false)
	if b.Selected != 0 {
		t.Fatalf("Home = %d", b.Selected)
	}
	b.Navigate(input.KeyEnd, false)
	if b.Selected != 9 {
		t.Fatalf("End = %d", b.Selected)
	}
}

func TestPageUpLandsAfterHeading(t *testing.T) {
	b := New(slots("x-xxx-xxxx"), 9)
	b.Height = 4
	b.PageUp()
	if b.Selected != 6 {
		t.Fatalf("PageUp onto heading = %d", b.Selected)
	}
}

func TestNavigateSideways(t *testing.T) {
	b := New(slots("xxx"), 0)
	if b.Navigate(input.KeyRight, false) {
		t.Fatal("Right moved a single column without sideways")
	}
	if !b.Navigate(input.KeyRight, true) || b.Selected != 1 {
		t.Fatal("sideways Right")
	}
	if b.Navigate('a', true) {
		t.Fatal("a letter is not navigation")
	}
}

func TestAtAndScroll(t *testing.T) {
	b := New(slots("xx-xxxxx"), 0)
	b.Height, b.Columns = 3, 2
	g := Geometry{Column: 3, Row: 6, CellWidth: 10, Gap: 2}
	for _, tc := range []struct{ col, row, want int }{
		{3, 6, 0}, {12, 7, 1}, {13, 6, -1}, {15, 6, 3}, {3, 8, -1}, {3, 9, -1}, {2, 6, -1},
	} {
		if got := b.At(g, -1, tc.col, tc.row); got != tc.want {
			t.Errorf("At(%d,%d) = %d, want %d", tc.col, tc.row, got, tc.want)
		}
	}
	b.PageDown()
	if got := b.At(g, -1, 3, 6); got != 6 {
		t.Fatalf("At on page 2 = %d", got)
	}
	list := New(slots("xxxxxxxxxx"), 8)
	if top := list.Scroll(0, 4); top != 5 {
		t.Fatalf("Scroll = %d", top)
	}
	list.Height = 4
	if got := list.At(Geometry{Column: 1, Row: 1, CellWidth: 20}, 5, 1, 2); got != 6 {
		t.Fatalf("At in scrolled window = %d", got)
	}
}

func TestMatchAndShortcut(t *testing.T) {
	if exact, longer := Match("m", []string{"M", "MA", "Q"}); !exact || !longer {
		t.Fatal("Match")
	}
	if exact, longer := Match("X", []string{"M"}); exact || longer {
		t.Fatal("Match unknown")
	}
	if Shortcut('Q', 0, "") != "[Q]" || Shortcut(1, 16, "") != "   " {
		t.Fatal("plain Shortcut")
	}
	if got := Shortcut('Q', 16, "\x1b[0m"); got != "\x1b[22;96m[\x1b[1;93mQ\x1b[22;96m]\x1b[0m\x1b[0m" {
		t.Fatalf("Shortcut = %q", got)
	}
}
