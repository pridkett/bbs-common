// Package doorlog is the contract a door uses to send its logs to the BBS
// that launched it, and the parser the BBS uses to read them.
//
// The host passes the write end of a pipe as an extra file descriptor and
// names it in AFTERBAUD_LOG_FD. The door writes one record per line: a JSON
// object shaped like the output of slog.NewJSONHandler ("time", "level",
// "msg" and any other keys as attributes). The host already knows which
// door, node and caller it handed the pipe to, so a record never says who
// wrote it.
//
// A Go door calls Open once at startup:
//
//	logger, closeLog := doorlog.Open(doorlog.Options{Fallback: "door.log"})
//	defer closeLog()
//	slog.SetDefault(logger)
//
// Doors in other languages can write the same JSON lines, or plain text
// lines, which the host stores at INFO.
package doorlog

import (
	"fmt"
	"log/slog"
	"strconv"
	"strings"
)

// Environment variables a host sets for a door.
const (
	// EnvFD names the file descriptor that receives log lines.
	EnvFD = "RENEGADE_LOG_FD"
	// EnvLevel is the lowest level the operator wants from this door:
	// debug, info, warn or error.
	EnvLevel = "RENEGADE_LOG_LEVEL"
	// EnvFormat is the line format version. Format is the only one.
	EnvFormat = "RENEGADE_LOG_FORMAT"
)

// Format is the version 1 line format: one JSON object per line.
const Format = "jsonl-1"

// DefaultFD is the descriptor hosts use: the first entry of exec.Cmd.ExtraFiles.
const DefaultFD = 3

// Limits a host applies to each record. Writers should stay under them.
const (
	MaxLine        = 16 << 10 // bytes in one line, newline excluded
	MaxMessage     = 2 << 10  // bytes in a message
	MaxAttrs       = 32       // top-level attributes in a record
	MaxKey         = 64       // bytes in an attribute key
	MaxAttrsBytes  = 14 << 10 // bytes of attributes, JSON encoded
	MaxStringValue = 4 << 10  // bytes in one attribute string
)

// Environment returns the variables a host adds to a door's environment
// when it passes the log pipe as fd and wants records at level and above.
func Environment(fd int, level slog.Level) []string {
	return []string{
		EnvFD + "=" + strconv.Itoa(fd),
		EnvLevel + "=" + LevelName(level),
		EnvFormat + "=" + Format,
	}
}

// LevelName is the lower-case name of level used in AFTERBAUD_LOG_LEVEL and
// in operator settings: debug, info, warn or error. Levels between the
// named ones round down to the nearest name.
func LevelName(level slog.Level) string {
	switch {
	case level >= slog.LevelError:
		return "error"
	case level >= slog.LevelWarn:
		return "warn"
	case level >= slog.LevelInfo:
		return "info"
	default:
		return "debug"
	}
}

// ParseLevel reads a level name in any case: debug, info, warn, warning or
// error, slog's offsets such as "ERROR+2" or "INFO-4", or a bare number in
// slog's scale. It reports false for anything else.
func ParseLevel(s string) (slog.Level, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return slog.Level(n), true
	}
	name, offset := s, 0
	if i := strings.IndexAny(s, "+-"); i > 0 {
		n, err := strconv.Atoi(s[i:])
		if err != nil {
			return 0, false
		}
		name, offset = s[:i], n
	}
	var level slog.Level
	switch strings.ToUpper(name) {
	case "DEBUG", "TRACE":
		level = slog.LevelDebug
	case "INFO", "NOTICE":
		level = slog.LevelInfo
	case "WARN", "WARNING":
		level = slog.LevelWarn
	case "ERROR", "ERR", "FATAL", "PANIC", "CRITICAL":
		level = slog.LevelError
	default:
		return 0, false
	}
	return level + slog.Level(offset), true
}

// Keep Environment and the exported keys stable for existing v1 hosts.
func hostValue(getenv func(string) string, name, legacy string) string {
	if value := getenv(name); value != "" {
		return value
	}
	return getenv(legacy)
}

// LevelFromEnv reads AFTERBAUD_LOG_LEVEL with getenv, returning fallback
// when it is unset or not a level.
func LevelFromEnv(getenv func(string) string, fallback slog.Level) slog.Level {
	if level, ok := ParseLevel(hostValue(getenv, "AFTERBAUD_LOG_LEVEL", EnvLevel)); ok {
		return level
	}
	return fallback
}

func fdFromEnv(getenv func(string) string) (int, error) {
	value := strings.TrimSpace(hostValue(getenv, "AFTERBAUD_LOG_FD", EnvFD))
	if value == "" {
		return -1, nil
	}
	fd, err := strconv.Atoi(value)
	if err != nil || fd < 3 {
		return -1, fmt.Errorf("doorlog: %s=%q is not a descriptor above 2", EnvFD, value)
	}
	if format := hostValue(getenv, "AFTERBAUD_LOG_FORMAT", EnvFormat); format != "" && format != Format {
		return -1, fmt.Errorf("doorlog: %s=%q is not supported (want %s)", EnvFormat, format, Format)
	}
	return fd, nil
}
