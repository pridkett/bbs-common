package terminal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// HotspotMap is operator-owned interaction metadata for a static ANSI screen.
// The last declared row is reserved for status. All coordinates are one-based.
type HotspotMap struct {
	Version int `json:"version"`
	Screen  struct {
		Columns int `json:"columns"`
		Rows    int `json:"rows"`
	} `json:"screen"`
	Hotspots []Hotspot `json:"hotspots"`
}

type HotspotBounds struct {
	Column int `json:"column"`
	Row    int `json:"row"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

type Hotspot struct {
	ID        string        `json:"id"`
	Label     string        `json:"label"`
	Command   string        `json:"command"`
	Bounds    HotspotBounds `json:"bounds"`
	Highlight struct {
		Foreground string         `json:"foreground,omitempty"`
		Background string         `json:"background,omitempty"`
		Bounds     *HotspotBounds `json:"bounds,omitempty"`
	} `json:"highlight"`
	Neighbors struct {
		Up    string `json:"up,omitempty"`
		Down  string `json:"down,omitempty"`
		Left  string `json:"left,omitempty"`
		Right string `json:"right,omitempty"`
	} `json:"neighbors,omitempty"`
}

var hotspotColors = map[string]int{
	"black": 30, "red": 31, "green": 32, "yellow": 33,
	"blue": 34, "magenta": 35, "cyan": 36, "white": 37,
	"brightBlack": 90, "brightRed": 91, "brightGreen": 92, "brightYellow": 93,
	"brightBlue": 94, "brightMagenta": 95, "brightCyan": 96, "brightWhite": 97,
}

func DecodeHotspotMap(data []byte) (*HotspotMap, error) {
	if len(data) == 0 || len(data) > 256*1024 {
		return nil, fmt.Errorf("hotspot sidecar must contain 1–262144 bytes")
	}
	var m HotspotMap
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return nil, err
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("trailing hotspot data")
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

func (b HotspotBounds) contains(x, y int) bool {
	return x >= b.Column && x-b.Column < b.Width && y >= b.Row && y-b.Row < b.Height
}

func hotspotID(id string) bool {
	if len(id) == 0 || len(id) > 32 || id[0] < 'a' || id[0] > 'z' {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func (m *HotspotMap) Validate() error {
	if m.Version != 1 {
		return fmt.Errorf("unsupported hotspot version %d", m.Version)
	}
	if _, err := NewProfile(m.Screen.Columns, m.Screen.Rows); err != nil {
		return err
	}
	if len(m.Hotspots) < 1 || len(m.Hotspots) > 200 {
		return fmt.Errorf("need 1–200 hotspots")
	}
	ids, commands := map[string]bool{}, map[string]bool{}
	validBounds := func(b HotspotBounds) bool {
		return b.Column >= 1 && b.Column <= m.Screen.Columns && b.Row >= 1 && b.Row < m.Screen.Rows &&
			b.Width > 0 && b.Width <= m.Screen.Columns-b.Column+1 && b.Height > 0 && b.Height <= m.Screen.Rows-b.Row
	}
	for i, h := range m.Hotspots {
		if !hotspotID(h.ID) || ids[h.ID] || !validShortcut(h.Command) || commands[h.Command] || h.Command == " " ||
			h.Label == "" || len(h.Label) > 80 || Plain(h.Label) != h.Label || !validBounds(h.Bounds) {
			return fmt.Errorf("invalid hotspot %q", h.ID)
		}
		ids[h.ID], commands[h.Command] = true, true
		if h.Highlight.Foreground == "" && h.Highlight.Background == "" {
			return fmt.Errorf("hotspot %s needs highlight colors", h.ID)
		}
		for _, color := range []string{h.Highlight.Foreground, h.Highlight.Background} {
			if _, ok := hotspotColors[color]; color != "" && !ok {
				return fmt.Errorf("invalid hotspot color %q", color)
			}
		}
		if b := h.Highlight.Bounds; b != nil && (!validBounds(*b) || !h.Bounds.contains(b.Column, b.Row) || !h.Bounds.contains(b.Column+b.Width-1, b.Row+b.Height-1)) {
			return fmt.Errorf("highlight must fit hotspot %s", h.ID)
		}
		for _, other := range m.Hotspots[:i] {
			a, b := h.Bounds, other.Bounds
			if a.Column < b.Column+b.Width && b.Column < a.Column+a.Width && a.Row < b.Row+b.Height && b.Row < a.Row+a.Height {
				return fmt.Errorf("overlapping hotspots %s and %s", h.ID, other.ID)
			}
		}
	}
	for _, h := range m.Hotspots {
		for _, id := range []string{h.Neighbors.Up, h.Neighbors.Down, h.Neighbors.Left, h.Neighbors.Right} {
			if id != "" && !ids[id] {
				return fmt.Errorf("unknown hotspot neighbor %q", id)
			}
		}
	}
	return nil
}

func (m *HotspotMap) Clone() *HotspotMap {
	if m == nil {
		return nil
	}
	v := *m
	v.Hotspots = append([]Hotspot(nil), m.Hotspots...)
	for i := range v.Hotspots {
		if b := v.Hotspots[i].Highlight.Bounds; b != nil {
			copy := *b
			v.Hotspots[i].Highlight.Bounds = &copy
		}
	}
	return &v
}

// active orders choices by the sidecar and requires coverage of every displayed
// command. Filtered commands remain in the graph solely to skip their neighbors.
func (m *HotspotMap) active(choices []Choice) ([]Choice, bool) {
	byKey := map[string]Choice{}
	for _, c := range choices {
		byKey[c.Key] = c
	}
	var ordered []Choice
	for _, h := range m.Hotspots {
		if c, ok := byKey[h.Command]; ok {
			ordered = append(ordered, c)
		}
	}
	return ordered, len(ordered) == len(choices)
}

func (m *HotspotMap) hit(x, y int, choices []Choice) int {
	for _, h := range m.Hotspots {
		if h.Bounds.contains(x, y) {
			for i, c := range choices {
				if c.Key == h.Command {
					return i
				}
			}
		}
	}
	return -1
}

func (m *HotspotMap) hotspot(key string) Hotspot {
	for _, h := range m.Hotspots {
		if h.Command == key {
			return h
		}
	}
	return Hotspot{}
}

func (h Hotspot) neighbor(direction string) string {
	switch direction {
	case "up":
		return h.Neighbors.Up
	case "down":
		return h.Neighbors.Down
	case "left":
		return h.Neighbors.Left
	case "right":
		return h.Neighbors.Right
	}
	return ""
}

func (m *HotspotMap) move(choices []Choice, selected int, direction string) int {
	current := m.hotspot(choices[selected].Key)
	next := current.neighbor(direction)
	for steps := 0; next != "" && steps < len(m.Hotspots); steps++ {
		var found Hotspot
		for _, h := range m.Hotspots {
			if h.ID == next {
				found = h
				break
			}
		}
		for i, c := range choices {
			if c.Key == found.Command {
				return i
			}
		}
		next = found.neighbor(direction)
	}
	// Compare doubled cell centers; prefer the nearest region in the requested
	// half-plane. Stable sidecar order breaks equal-distance ties.
	x, y := 2*current.Bounds.Column+current.Bounds.Width, 2*current.Bounds.Row+current.Bounds.Height
	best, score := selected, int(^uint(0)>>1)
	for i, c := range choices {
		b := m.hotspot(c.Key).Bounds
		dx, dy := 2*b.Column+b.Width-x, 2*b.Row+b.Height-y
		if direction == "up" && dy >= 0 || direction == "down" && dy <= 0 || direction == "left" && dx >= 0 || direction == "right" && dx <= 0 {
			continue
		}
		if distance := dx*dx + dy*dy; distance < score {
			best, score = i, distance
		}
	}
	return best
}

func (h Hotspot) highlightSGR() string {
	var values []string
	if c, ok := hotspotColors[h.Highlight.Foreground]; ok {
		values = append(values, fmt.Sprint(c))
	}
	if c, ok := hotspotColors[h.Highlight.Background]; ok {
		values = append(values, fmt.Sprint(c+10))
	}
	// Suppress inverse/conceal so the requested highlight colors stay visible.
	return "\x1b[27;28;" + strings.Join(values, ";") + "m"
}
