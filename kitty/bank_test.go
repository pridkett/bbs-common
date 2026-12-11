package kitty

import (
	"fmt"
	"image"
	"image/color"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// fakeTerminal keeps the image state a Kitty terminal would after the
// commands this package sends: stored images and their visible placements.
type fakeTerminal struct {
	images     map[uint32]bool
	placements map[[2]uint32]image.Point // image and placement ID to cell
	errors     []string
}

var (
	apcPattern  = regexp.MustCompile("\x1b(?:\\[([0-9]+);([0-9]+)H|_G([^;\x1b]*)(?:;[^\x1b]*)?\x1b\\\\|\\[2J|c)")
	fieldsSplit = regexp.MustCompile(`([a-zA-Z])=(-?[0-9]+|[a-zA-Z])`)
)

func newFakeTerminal() *fakeTerminal {
	return &fakeTerminal{images: map[uint32]bool{}, placements: map[[2]uint32]image.Point{}}
}

func (t *fakeTerminal) write(output string) {
	var cursor image.Point
	for _, m := range apcPattern.FindAllStringSubmatch(output, -1) {
		switch {
		case m[1] != "":
			fmt.Sscan(m[2], &cursor.X)
			fmt.Sscan(m[1], &cursor.Y)
		case m[0] == "\x1b[2J" || m[0] == "\x1bc":
			// A full clear deletes placements and, with them, stored images.
			clear(t.placements)
			clear(t.images)
		default:
			f := map[string]string{}
			for _, kv := range fieldsSplit.FindAllStringSubmatch(m[3], -1) {
				f[kv[1]] = kv[2]
			}
			var id, pid uint32
			fmt.Sscan(f["i"], &id)
			fmt.Sscan(f["p"], &pid)
			switch f["a"] {
			case "t", "T":
				if f["i"] != "" { // later chunks carry no ID
					t.images[id] = true
				}
				if f["a"] == "T" {
					t.placements[[2]uint32{id, pid}] = cursor
				}
			case "p":
				if !t.images[id] {
					t.errors = append(t.errors, fmt.Sprintf("ENOENT placing image %d", id))
					continue
				}
				t.placements[[2]uint32{id, pid}] = cursor
			case "d":
				for key := range t.placements {
					if f["d"] == "a" || key[0] == id && (f["d"] == "I" || key[1] == pid) {
						delete(t.placements, key)
					}
				}
				if f["d"] == "I" {
					delete(t.images, id)
				}
			}
		}
	}
}

func (t *fakeTerminal) visible() []string {
	var out []string
	for key, at := range t.placements {
		out = append(out, fmt.Sprintf("%d/%d@%d,%d", key[0], key[1], at.X, at.Y))
	}
	slices.Sort(out)
	return out
}

func testPNG(t *testing.T, size int, shade uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for i := range img.Pix {
		img.Pix[i] = shade
	}
	img.SetNRGBA(0, 0, color.NRGBA{A: 255})
	data, err := encodeFramePNG(img)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestBankThemedMenuAndDoorAsset runs a BBS session's image traffic: a
// themed menu entered and left repeatedly, a door sprite that moves and is
// removed, a budget too small for every asset, a terminal reset and
// graphics being switched off.
func TestBankThemedMenuAndDoorAsset(t *testing.T) {
	backdrop, sprite, scene := testPNG(t, 32, 1), testPNG(t, 32, 2), testPNG(t, 32, 3)
	const each = 32 * 32 * 4
	bank := Bank{Limit: 2 * each}
	term := newFakeTerminal()
	uploads := 0
	send := func(output string) {
		t.Helper()
		uploads += strings.Count(output, "a=t,")
		term.write(output)
		if len(term.errors) > 0 {
			t.Fatalf("terminal errors: %v", term.errors)
		}
	}
	menu := Placement{PlacementID: 1, Row: 1, Col: 1, Cols: 80, Rows: 24, Z: ZUnderBackgrounds}
	enterMenu := func() { send(bank.Show(backdrop, menu)) }
	leaveMenu := func() { send(bank.ClearPlacements()) }

	for range 3 {
		enterMenu()
		leaveMenu()
	}
	if uploads != 1 || len(term.images) != 1 || len(term.placements) != 0 {
		t.Fatalf("repeated menu entry: %d uploads, terminal %v %v", uploads, term.images, term.visible())
	}

	// A door places a sprite, moves it, and removes it. The data stays.
	piece := Placement{PlacementID: 7, Row: 5, Col: 10, Cols: 2, Rows: 1}
	send(bank.Show(sprite, piece))
	spriteID := ContentID(sprite)
	piece.Col = 20
	send(bank.Show(sprite, piece))
	if uploads != 2 || !slices.Equal(term.visible(), []string{fmt.Sprintf("%d/7@20,5", spriteID)}) {
		t.Fatalf("moved sprite: %d uploads, visible %v", uploads, term.visible())
	}
	piece.ImageID = spriteID
	send(bank.Remove(piece))
	if !term.images[spriteID] || len(term.placements) != 0 {
		t.Fatal("removing the placement freed its data")
	}

	// A third asset exceeds the budget. The backdrop, unplaced and least
	// recently used, makes room; the scene on screen is never evicted.
	send(bank.Show(scene, Placement{PlacementID: 1, Row: 1, Col: 1, Cols: 40, Rows: 12}))
	if term.images[ContentID(backdrop)] || !term.images[spriteID] || bank.Stored() != 2*each {
		t.Fatalf("eviction kept %v, stored %d", term.images, bank.Stored())
	}
	send(bank.ClearPlacements())
	enterMenu()
	if uploads != 4 || !term.images[ContentID(backdrop)] || bank.Stored() > 2*each {
		t.Fatalf("re-entry after eviction: %d uploads, %v, stored %d", uploads, term.images, bank.Stored())
	}

	// A terminal reset drops everything. Restore puts the menu back.
	send(bank.Show(sprite, piece))
	before := term.visible()
	send("\x1bc")
	bank.Lost()
	send(bank.Restore())
	if !slices.Equal(term.visible(), before) {
		t.Fatalf("restored %v, want %v", term.visible(), before)
	}

	// One image reported missing is uploaded again on its next use.
	send(Delete(spriteID, "I", 0)) // e.g. the client evicted it
	bank.Missing(spriteID)
	send(bank.Show(sprite, piece))
	if !term.images[spriteID] {
		t.Fatal("missing image was not uploaded again")
	}

	// Graphics switched off: nothing is left in the terminal.
	send(bank.Reset())
	if len(term.images) != 0 || len(term.placements) != 0 || bank.Stored() != 0 {
		t.Fatalf("after Reset: %v %v, stored %d", term.images, term.visible(), bank.Stored())
	}
}

func TestBankKeepsPlacedAssetsOverBudget(t *testing.T) {
	first, second := testPNG(t, 16, 1), testPNG(t, 16, 2)
	bank := Bank{Limit: 16 * 16 * 4}
	term := newFakeTerminal()
	term.write(bank.Show(first, Placement{PlacementID: 1, Row: 1, Col: 1}))
	term.write(bank.Show(second, Placement{PlacementID: 1, Row: 2, Col: 1}))
	if len(term.images) != 2 || len(term.placements) != 2 || len(term.errors) != 0 {
		t.Fatalf("placed assets were freed for room: %v %v %v", term.images, term.visible(), term.errors)
	}
	if got := bank.Release(ContentID(first)); got != Delete(ContentID(first), "I", 0) || bank.Stored() != 16*16*4 {
		t.Fatalf("Release = %q, stored %d", got, bank.Stored())
	}
}

func TestDropWatchFindsSplitSequences(t *testing.T) {
	var w DropWatch
	if w.Scan([]byte("hello\x1b[")) || !w.Scan([]byte("2Jworld")) {
		t.Fatal("missed a clear split across writes")
	}
	if w.Scan([]byte("\x1b_Ga=d,d=a,q=2\x1b\\")) {
		t.Fatal("placement clear counted as a drop by default")
	}
	w.PlacementClearFreesData = true
	if !w.Scan([]byte("\x1b_Ga=d,d=a,q=2\x1b\\")) {
		t.Fatal("placement clear not counted for clients that free data")
	}
	if w.Scan([]byte("\x1b[2K plain text")) {
		t.Fatal("line erase counted as a drop")
	}
}
