// Package doorctx is the launch context a BBS hands a door game: who is
// playing, how long they have, and what their terminal can do. The BBS
// marshals a Context into the door's environment; the door calls Load.
//
// Version 1 is the Afterbaud door launch context. A host sets
// AFTERBAUD_CONTEXT_JSON (preferred) or AFTERBAUD_CONTEXT (a file path).
package doorctx

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/pridkett/bbs-common/kitty"
	"github.com/pridkett/bbs-common/tap"
)

// Environment variables a host sets for a door.
const (
	// EnvJSON holds the context inline.
	EnvJSON = "RENEGADE_CONTEXT_JSON"
	// EnvFile names a file holding the context.
	EnvFile = "RENEGADE_CONTEXT"
	// EnvKittyGraphics is "1" when the door may send Kitty images and "0"
	// when it must not. It overrides the context's kitty_graphics.
	EnvKittyGraphics = "RENEGADE_KITTY_GRAPHICS"
)

// Environment variables that describe a local session run from a shell.
const (
	EnvLocalAlias   = "DOOR_ALIAS"
	EnvLocalMinutes = "DOOR_MINUTES"
	EnvLocalBaud    = "DOOR_BAUD"
)

// MaxSize is the largest context Load accepts.
const MaxSize = 64 * 1024

// Version is the context version this package reads and writes.
const Version = 1

// Context is the version 1 door launch context.
type Context struct {
	// Companion is present only on participating live terminal launches.
	// Never persist it in a save, public log or spectator stream.
	Companion             *CompanionLink        `json:"companion,omitempty"`
	Version               int                   `json:"version"`
	BoardID               string                `json:"board_id,omitempty"`
	InstallationID        string                `json:"installation_id,omitempty"`
	ServiceIdentityStatus ServiceIdentityStatus `json:"service_identity_status,omitempty"`
	ServiceIdentity       *ServiceIdentity      `json:"service_identity,omitempty"`
	PlayerID              int64                 `json:"player_id"`
	Alias                 string                `json:"alias"`
	Node                  int                   `json:"node"`
	Security              int                   `json:"security"`
	Operator              bool                  `json:"operator,omitempty"` // Board-authenticated operator role.
	SecondsLeft           int                   `json:"seconds_left"`
	Terminal              Terminal              `json:"terminal"`
	// KittyGraphics is set when the host verified Kitty graphics support and
	// the caller allows images. A door must not send images otherwise.
	KittyGraphics bool `json:"kitty_graphics,omitempty"`
	// KittyFrames lists the Kitty frame features the host verified with
	// kitty.Probe.DetectFrames. It only applies while KittyGraphics is set.
	KittyFrames kitty.FrameCapabilities `json:"kitty_frames,omitzero"`
	// BaudRate is the caller's simulated modem speed in bps; 0 is unlimited.
	BaudRate int             `json:"baud_rate,omitempty"`
	Audio    *tap.Capability `json:"audio,omitempty"`
}

// Terminal is the caller's screen size in cells.
type Terminal struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

// ServiceIdentityStatus is the board's diagnostic for an installation sender.
type ServiceIdentityStatus string

const (
	ServiceIdentityReady             ServiceIdentityStatus = "ready"
	ServiceIdentityMissingBinding    ServiceIdentityStatus = "missing_binding"
	ServiceIdentityDisabled          ServiceIdentityStatus = "disabled"
	ServiceIdentityMissingPermission ServiceIdentityStatus = "missing_permission"
	ServiceIdentityWrongInstallation ServiceIdentityStatus = "wrong_installation"
	ServiceIdentityBoardUnavailable  ServiceIdentityStatus = "board_unavailable"
)

// ServiceIdentity describes the board-managed sender assigned to a door
// installation. It is display metadata and contains no credential.
type ServiceIdentity struct {
	ID              string   `json:"id"`
	DisplayName     string   `json:"display_name"`
	InstallationID  string   `json:"installation_id"`
	AllowedServices []string `json:"allowed_services"`
}

// PlayerKey identifies a caller across sessions: board and account, not the
// alias, which a user can change.
func (c Context) PlayerKey() string {
	return c.BoardID + ":" + strconv.FormatInt(c.PlayerID, 10)
}

// Keep the exported v1 keys stable for existing host programs.
func lookupHost(name, legacy string) (string, bool) {
	if v, ok := os.LookupEnv(name); ok {
		return v, true
	}
	return os.LookupEnv(legacy)
}

func hostFile() string {
	name, _ := lookupHost("AFTERBAUD_CONTEXT", EnvFile)
	return name
}

// Hosted reports whether the environment carries a host's launch context.
func Hosted() bool {
	_, inline := lookupHost("AFTERBAUD_CONTEXT_JSON", EnvJSON)
	return inline || hostFile() != ""
}

// Load reads the host's context, preferring inline JSON. Without one, it
// describes a local session from DOOR_ALIAS, DOOR_MINUTES and DOOR_BAUD.
func Load() (Context, error) {
	var c Context
	data, inline := lookupHost("AFTERBAUD_CONTEXT_JSON", EnvJSON)
	path := hostFile()
	if inline || path != "" {
		if !inline {
			b, err := os.ReadFile(path)
			if err != nil {
				return c, err
			}
			data = string(b)
		}
		var err error
		if c, err = Parse([]byte(data)); err != nil {
			return c, err
		}
	} else {
		c = Local(os.Getenv(EnvLocalAlias))
		if m, err := strconv.Atoi(os.Getenv(EnvLocalMinutes)); err == nil {
			c.SecondsLeft = m * 60
		}
		if baud, err := strconv.Atoi(os.Getenv(EnvLocalBaud)); err == nil {
			c.BaudRate = max(0, baud)
		}
	}
	if enabled, ok := lookupHost("AFTERBAUD_KITTY_GRAPHICS", EnvKittyGraphics); ok {
		c.KittyGraphics = enabled == "1"
	}
	if !c.KittyGraphics {
		c.KittyFrames = kitty.FrameCapabilities{}
	}
	return c, nil
}

// Parse decodes and checks a context, filling in defaults for missing fields.
func Parse(data []byte) (Context, error) {
	var c Context
	if len(data) > MaxSize {
		return c, fmt.Errorf("launch context exceeds 64 KiB")
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("invalid door launch context: %w", err)
	}
	if c.Version != Version {
		return c, fmt.Errorf("unsupported door launch context version %d", c.Version)
	}
	if c.Alias == "" {
		return c, fmt.Errorf("door launch context has no alias")
	}
	c.BaudRate = max(0, c.BaudRate)
	c.defaults()
	return c, nil
}

// Local describes a sysop playing from the console.
func Local(alias string) Context {
	if alias == "" {
		alias = "Sysop"
	}
	c := Context{Version: Version, BoardID: "local", PlayerID: 1, Alias: alias, Node: 1,
		Security: 255, SecondsLeft: 60 * 60}
	c.defaults()
	return c
}

func (c *Context) defaults() {
	if c.Terminal.Cols == 0 {
		c.Terminal.Cols = 80
	}
	if c.Terminal.Rows == 0 {
		c.Terminal.Rows = 24
	}
}
