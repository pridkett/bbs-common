// Package theme loads Kitty theme packs: backdrop images plus JSON sidecars
// that place live text and lightbar regions over them. A pack dresses menus
// for callers with Kitty graphics without changing what the menus contain;
// the menu document stays the only source of commands, keys and access.
//
// A pack is a directory:
//
//	theme.json          name, design grid, optional "extends"
//	frame.png           generic deck frame for menus without a screen
//	frame.kitty.json
//	screens/<id>.png    a screen for one menu ID, with <id>.kitty.json
//	pages/<id>.kitty.json  non-menu pages with live content
//	sounds/sounds.json  optional cues and screen music (see tap.Pack); they
//	                    play for web callers with Sound on, with or without
//	                    Kitty graphics
package theme

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/png" // decode screen sizes
	"io"
	"io/fs"
	"path"
	"regexp"

	"github.com/pridkett/bbs-common/tap"
)

const (
	maxImageBytes = 512 << 10
	maxPackBytes  = 16 << 20
)

// Theme is a validated, immutable theme pack.
type Theme struct {
	Name  string
	Frame Screen
	// Sounds is the pack in the theme's sounds/ folder (see tap.Pack), the
	// parent's when the theme has none, or nil.
	Sounds  *tap.Pack
	screens map[string]Screen
	pages   map[string]Screen
	parent  *Theme
}

// Screen is one backdrop and its sidecar.
type Screen struct {
	ID      string
	Image   []byte
	Sidecar Sidecar
	// Builtin reports whether this screen came from LoadBuiltin.
	Builtin bool
	// Focus holds each hotspot's focus art by region ID (see Region.Focus).
	Focus map[string][]byte
}

// Sidecar describes where live content goes over a backdrop, in cells of
// its design grid.
type Sidecar struct {
	Version int    `json:"version"`
	Image   string `json:"image"`
	Grid    Grid   `json:"grid"`
	// Fit is "stretch" (scale to the whole terminal) or "center" (keep the
	// design grid's size and center it).
	Fit     string   `json:"fit,omitempty"`
	Regions []Region `json:"regions"`
}

// Grid is a design size in terminal cells.
type Grid struct {
	Columns int `json:"columns"`
	Rows    int `json:"rows"`
}

// Bounds is a one-based cell rectangle.
type Bounds struct {
	Column int `json:"column"`
	Row    int `json:"row"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Region is one area of a screen. Kinds:
//   - "hotspot": a clickable area of the art that runs one menu command;
//     its key and label are printed in its Label cells, and optional Focus
//     art lights it while it has focus.
//   - "text": live text; source is title, subtitle, detail, prompt or a page body.
//   - "list": a lightbar list; Source "unclaimed" holds every visible menu
//     entry that no hotspot claims, in menu order.
type Region struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Source string `json:"source,omitempty"`
	Color  string `json:"color,omitempty"`
	// Text regions may display a fixed caption instead of a live source.
	Literal string `json:"literal,omitempty"`
	Align   string `json:"align,omitempty"`
	Columns int    `json:"columns,omitempty"`
	Bounds  Bounds `json:"bounds"`
	// Command and Label apply to hotspots: the menu shortcut the area runs,
	// and the cells inside Bounds where its key and label are printed.
	Command string  `json:"command,omitempty"`
	Label   *Bounds `json:"label,omitempty"`
	// Focus optionally names a PNG beside the sidecar, the backdrop's size,
	// that is laid over the backdrop while this hotspot has focus. It is
	// transparent except for the lit button, which may be any shape, so
	// focus needs no colored cells.
	Focus string `json:"focus,omitempty"`
}

// Colors are the theme palette names a region may use, as RGB.
var Colors = map[string][3]uint8{
	"chrome":   {232, 244, 255},
	"cyan":     {0, 240, 255},
	"magenta":  {255, 43, 214},
	"phosphor": {57, 255, 20},
	"amber":    {255, 176, 0},
	"red":      {255, 42, 61},
	"dim":      {120, 140, 170},
}

type manifest struct {
	Version int    `json:"version"`
	Name    string `json:"name"`
	Extends string `json:"extends,omitempty"`
	Grid    Grid   `json:"grid"`
}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// LoadBuiltin loads the application's bundled pack. Its screens are
// marked Builtin so callers can give operator artwork priority.
func LoadBuiltin(fsys fs.FS) (*Theme, error) {
	return load(fsys, nil, true)
}

// LoadFS reads a theme, resolving extends only against explicitly supplied
// parent names. A standalone pack may pass nil.
func LoadFS(fsys fs.FS, parents map[string]*Theme) (*Theme, error) {
	m, err := readManifest(fsys)
	if err != nil {
		return nil, err
	}
	var parent *Theme
	if m.Extends != "" {
		parent = parents[m.Extends]
		if parent == nil {
			return nil, fmt.Errorf("theme.json: unknown parent %q", m.Extends)
		}
	}
	return load(fsys, parent, false)
}

func readManifest(fsys fs.FS) (manifest, error) {
	var m manifest
	if err := decodeJSON(fsys, "theme.json", &m); err != nil {
		return m, err
	}
	if m.Version != 1 {
		return m, fmt.Errorf("theme.json: unsupported version %d", m.Version)
	}
	if m.Name == "" || len(m.Name) > 64 {
		return m, errors.New("theme.json: name must be 1–64 bytes")
	}
	return m, nil
}

func load(fsys fs.FS, parent *Theme, builtin bool) (*Theme, error) {
	m, err := readManifest(fsys)
	if err != nil {
		return nil, err
	}
	t := &Theme{Name: m.Name, screens: map[string]Screen{}, pages: map[string]Screen{}, parent: parent}
	total := 0
	t.Frame, err = readScreen(fsys, "frame", "frame.kitty.json", &total, nil, false)
	switch {
	case errors.Is(err, fs.ErrNotExist) && parent != nil:
		t.Frame = parent.Frame
	case err != nil:
		return nil, err
	default:
		t.Frame.Builtin = builtin
	}
	if t.Sounds, err = readSounds(fsys); err != nil {
		return nil, err
	}
	if t.Sounds == nil && parent != nil {
		t.Sounds = parent.Sounds
	}
	for _, dir := range []string{"screens", "pages"} {
		entries, err := fs.ReadDir(fsys, dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for _, e := range entries {
			id, ok := cutSuffix(e.Name(), ".kitty.json")
			if !ok || e.IsDir() {
				continue
			}
			if !idPattern.MatchString(id) {
				return nil, fmt.Errorf("%s/%s: %q is not a valid ID", dir, e.Name(), id)
			}
			s, err := readScreen(fsys, id, path.Join(dir, e.Name()), &total, t.Frame.Image, dir == "pages")
			if err != nil {
				return nil, err
			}
			s.Builtin = builtin
			if dir == "pages" {
				t.pages[id] = s
			} else {
				t.screens[id] = s
			}
		}
	}
	return t, nil
}

// readSounds loads sounds/sounds.json, or returns nil when there is none.
func readSounds(fsys fs.FS) (*tap.Pack, error) {
	if _, err := fs.Stat(fsys, path.Join("sounds", tap.PackFile)); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	sub, err := fs.Sub(fsys, "sounds")
	if err != nil {
		return nil, err
	}
	pack, err := tap.LoadPack(sub)
	if err != nil {
		return nil, fmt.Errorf("sounds/%w", err)
	}
	return pack, nil
}

func cutSuffix(s, suffix string) (string, bool) {
	if len(s) <= len(suffix) || s[len(s)-len(suffix):] != suffix {
		return "", false
	}
	return s[:len(s)-len(suffix)], true
}

func readScreen(fsys fs.FS, id, sidecarPath string, total *int, frame []byte, page bool) (Screen, error) {
	s := Screen{ID: id}
	if err := decodeJSON(fsys, sidecarPath, &s.Sidecar); err != nil {
		return s, err
	}
	if err := s.Sidecar.validateFor(page); err != nil {
		return s, fmt.Errorf("%s: %w", sidecarPath, err)
	}
	var data []byte
	var cfg image.Config
	var err error
	if s.Sidecar.Image == "@frame" {
		if frame == nil {
			return s, errors.New("frame cannot reference itself")
		}
		data = frame
		cfg, _, err = image.DecodeConfig(bytes.NewReader(frame))
	} else {
		data, cfg, err = readPNG(fsys, sidecarPath, s.Sidecar.Image, total)
	}
	if err != nil {
		return s, err
	}
	if cfg.Width < 64 || cfg.Height < 32 || cfg.Width > 4096 || cfg.Height > 4096 {
		return s, fmt.Errorf("%s: %d×%d px is outside 64×32–4096×4096", path.Join(path.Dir(sidecarPath), s.Sidecar.Image), cfg.Width, cfg.Height)
	}
	s.Image = data
	for _, r := range s.Sidecar.Regions {
		if r.Focus == "" {
			continue
		}
		art, focus, err := readPNG(fsys, sidecarPath, r.Focus, total)
		if err != nil {
			return s, err
		}
		// Same size as the backdrop, so the two scale identically and
		// the lit button lands exactly on the one in the backdrop.
		if focus.Width != cfg.Width || focus.Height != cfg.Height {
			return s, fmt.Errorf("%s: %d×%d px must match the backdrop's %d×%d", path.Join(path.Dir(sidecarPath), r.Focus), focus.Width, focus.Height, cfg.Width, cfg.Height)
		}
		if s.Focus == nil {
			s.Focus = map[string][]byte{}
		}
		s.Focus[r.ID] = art
	}
	return s, nil
}

// readPNG reads a PNG named in a sidecar and counts it against the pack.
func readPNG(fsys fs.FS, sidecarPath, name string, total *int) ([]byte, image.Config, error) {
	imagePath := path.Join(path.Dir(sidecarPath), name)
	data, err := fs.ReadFile(fsys, imagePath)
	if err != nil {
		return nil, image.Config{}, fmt.Errorf("%s: image: %w", sidecarPath, err)
	}
	if len(data) > maxImageBytes {
		return nil, image.Config{}, fmt.Errorf("%s: %d bytes is over the %d KiB image limit", imagePath, len(data), maxImageBytes>>10)
	}
	if *total += len(data); *total > maxPackBytes {
		return nil, image.Config{}, fmt.Errorf("%s: the pack is over %d MiB", imagePath, maxPackBytes>>20)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != "png" {
		return nil, image.Config{}, fmt.Errorf("%s: not a PNG image", imagePath)
	}
	return data, cfg, nil
}

func decodeJSON(fsys fs.FS, name string, v any) error {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return err
	}
	if len(data) > 256<<10 {
		return fmt.Errorf("%s: over 256 KiB", name)
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("%s: trailing JSON", name)
	}
	return nil
}

func (s Sidecar) validateFor(page bool) error {
	if s.Version != 1 {
		return fmt.Errorf("unsupported version %d", s.Version)
	}
	if s.Image == "" || path.Base(s.Image) != s.Image {
		return errors.New("image must name a file beside the sidecar")
	}
	if s.Grid.Columns < 40 || s.Grid.Columns > 240 || s.Grid.Rows < 20 || s.Grid.Rows > 100 {
		return fmt.Errorf("grid %d×%d is outside 40×20–240×100", s.Grid.Columns, s.Grid.Rows)
	}
	switch s.Fit {
	case "", "stretch", "center":
	default:
		return fmt.Errorf("fit %q: use stretch or center", s.Fit)
	}
	ids := map[string]bool{}
	lists := 0
	commands := map[string]bool{}
	var hotspots []Bounds
	for i, r := range s.Regions {
		where := fmt.Sprintf("regions[%d]", i)
		if !idPattern.MatchString(r.ID) || ids[r.ID] {
			return fmt.Errorf("%s: id %q is invalid or repeated", where, r.ID)
		}
		ids[r.ID] = true
		b := r.Bounds
		if b.Column < 1 || b.Row < 1 || b.Width < 1 || b.Height < 1 ||
			b.Column > s.Grid.Columns-b.Width+1 || b.Row > s.Grid.Rows-b.Height+1 {
			return fmt.Errorf("%s: bounds fall outside the %d×%d grid", where, s.Grid.Columns, s.Grid.Rows)
		}
		if _, ok := Colors[r.Color]; r.Color != "" && !ok {
			return fmt.Errorf("%s: unknown color %q", where, r.Color)
		}
		if r.Kind != "hotspot" && (r.Command != "" || r.Label != nil || r.Focus != "") {
			return fmt.Errorf("%s: command, label and focus apply only to hotspots", where)
		}
		if page && r.Kind != "text" {
			return fmt.Errorf("%s: pages accept only text regions", where)
		}
		if r.Kind != "text" && (r.Align != "" || r.Literal != "") {
			return fmt.Errorf("%s: align and literal require text", where)
		}
		switch r.Kind {
		case "hotspot":
			if !validCommand(r.Command) || commands[r.Command] {
				return fmt.Errorf("%s: command %q is invalid or repeated", where, r.Command)
			}
			commands[r.Command] = true
			if r.Focus != "" && (path.Base(r.Focus) != r.Focus || r.Focus == s.Image) {
				return fmt.Errorf("%s: focus must name another file beside the sidecar", where)
			}
			if r.Source != "" || r.Columns != 0 {
				return fmt.Errorf("%s: hotspots take no source or columns", where)
			}
			if r.Label == nil || !inside(*r.Label, b) || r.Label.Height != 1 {
				return fmt.Errorf("%s: label must be one row inside the hotspot's bounds", where)
			}
			for _, other := range hotspots {
				if overlap(b, other) {
					return fmt.Errorf("%s: overlaps another hotspot", where)
				}
			}
			hotspots = append(hotspots, b)
		case "text":
			if (r.Source == "") == (r.Literal == "") {
				return fmt.Errorf("%s: specify exactly one source or literal", where)
			}
			switch r.Source {
			case "", "title", "subtitle", "detail", "prompt":
			case "body":
				if !page {
					return fmt.Errorf("%s: body requires a page", where)
				}
			default:
				return fmt.Errorf("%s: unknown text source %q", where, r.Source)
			}
			switch r.Align {
			case "", "left", "center", "right":
			default:
				return fmt.Errorf("%s: unknown alignment %q", where, r.Align)
			}
			if r.Columns != 0 {
				return fmt.Errorf("%s: columns apply only to lists", where)
			}
		case "list":
			if r.Source != "unclaimed" {
				return fmt.Errorf("%s: list source %q: use unclaimed", where, r.Source)
			}
			if r.Columns < 0 || r.Columns > 4 {
				return fmt.Errorf("%s: columns must be 1–4", where)
			}
			// The lightbar footer and status take the two rows below a list.
			// Screens with hotspots draw their status on the last row instead.
			if b.Row+b.Height+2 > s.Grid.Rows && !s.hasHotspots() {
				return fmt.Errorf("%s: leave two rows below the list for its footer and status", where)
			}
			lists++
		default:
			return fmt.Errorf("%s: unknown kind %q", where, r.Kind)
		}
	}
	if page {
		return nil
	}
	if lists != 1 {
		return fmt.Errorf("need exactly one list region, found %d", lists)
	}
	list, _ := s.Region("list")
	for _, h := range hotspots {
		if overlap(list.Bounds, h) {
			return errors.New("the list region overlaps a hotspot")
		}
	}
	return nil
}

func (s Sidecar) hasHotspots() bool {
	for _, r := range s.Regions {
		if r.Kind == "hotspot" {
			return true
		}
	}
	return false
}

// validCommand accepts menu shortcuts as the menu document writes them:
// 1–16 printable ASCII characters without lowercase letters.
func validCommand(c string) bool {
	if len(c) < 1 || len(c) > 16 {
		return false
	}
	for _, b := range []byte(c) {
		if b < 33 || b > 126 || b >= 'a' && b <= 'z' {
			return false
		}
	}
	return true
}

func inside(inner, outer Bounds) bool {
	return inner.Column >= outer.Column && inner.Row >= outer.Row && inner.Width >= 1 && inner.Height >= 1 &&
		inner.Column <= outer.Column+outer.Width-inner.Width && inner.Row <= outer.Row+outer.Height-inner.Height
}

func overlap(a, b Bounds) bool {
	return a.Column < b.Column+b.Width && b.Column < a.Column+a.Width && a.Row < b.Row+b.Height && b.Row < a.Row+a.Height
}

// Screen returns the screen for a menu ID. exact is false when the menu has
// no screen of its own and the generic frame stands in.
func (t *Theme) Screen(menuID string) (s Screen, exact bool) {
	for p := t; p != nil; p = p.parent {
		if s, ok := p.screens[menuID]; ok {
			return s, true
		}
	}
	return t.Frame, false
}

// Page looks up a non-interactive layout separately from command menus.
func (t *Theme) Page(id string) (Screen, bool) {
	for p := t; p != nil; p = p.parent {
		if s, ok := p.pages[id]; ok {
			return s, true
		}
	}
	return Screen{}, false
}

// Region returns the region with the given kind, if any; for kinds that may
// repeat it returns the first.
func (s Sidecar) Region(kind string) (Region, bool) {
	for _, r := range s.Regions {
		if r.Kind == kind {
			return r, true
		}
	}
	return Region{}, false
}

// Placement is where a screen lands on a terminal of the given size: the
// image's cell rectangle and a function that maps design-grid bounds to
// terminal cells.
type Placement struct {
	Row, Column, Cols, Rows int
	scaleX, scaleY          float64
}

// Place fits the sidecar's grid to a terminal. ok is false when the
// terminal is smaller than the design grid allows.
func (s Sidecar) Place(cols, rows int) (p Placement, ok bool) {
	if cols < 64 || rows < 20 {
		return p, false
	}
	if s.Fit == "center" {
		if cols < s.Grid.Columns || rows < s.Grid.Rows {
			return p, false
		}
		return Placement{Row: (rows-s.Grid.Rows)/2 + 1, Column: (cols-s.Grid.Columns)/2 + 1,
			Cols: s.Grid.Columns, Rows: s.Grid.Rows, scaleX: 1, scaleY: 1}, true
	}
	return Placement{Row: 1, Column: 1, Cols: cols, Rows: rows,
		scaleX: float64(cols) / float64(s.Grid.Columns), scaleY: float64(rows) / float64(s.Grid.Rows)}, true
}

// Map converts design-grid bounds to terminal cells. Edges scale and round
// independently so neighbouring regions never overlap.
func (p Placement) Map(b Bounds) Bounds {
	edge := func(v int, scale float64) int { return int(float64(v)*scale + 0.5) }
	left, top := edge(b.Column-1, p.scaleX), edge(b.Row-1, p.scaleY)
	right, bottom := edge(b.Column-1+b.Width, p.scaleX), edge(b.Row-1+b.Height, p.scaleY)
	return Bounds{Column: p.Column + left, Row: p.Row + top, Width: max(1, right-left), Height: max(1, bottom-top)}
}
