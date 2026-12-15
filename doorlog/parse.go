package doorlog

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pridkett/bbs-common/ansi"
)

// Record is one parsed log line, cleaned for display on a terminal.
type Record struct {
	// Time is the writer's own timestamp, or zero when the line had none.
	Time    time.Time
	Level   slog.Level
	Message string
	// Attrs holds every other key. Values are strings, json.Number, bools,
	// nil, []any or map[string]any. Nil when there are none.
	Attrs map[string]any
	// Truncated reports that the line, message or attributes were cut.
	Truncated bool
}

// ParseLine reads one line in any of the forms a door may write: a JSON
// object (slog.JSONHandler), slog.TextHandler's key=value form, or plain
// text. Plain text becomes a record at plainLevel whose message is the
// text. Escape sequences and control characters are removed from every
// string, so a record can be printed on an operator's terminal as it is.
// A blank line returns false.
func ParseLine(line []byte, plainLevel slog.Level) (Record, bool) {
	var r Record
	if len(line) > MaxLine {
		line, r.Truncated = line[:MaxLine], true
	}
	line = bytes.TrimRight(line, "\r\n")
	if len(bytes.TrimSpace(line)) == 0 {
		return Record{}, false
	}
	if !utf8.Valid(line) {
		line = bytes.ToValidUTF8(line, []byte("�"))
	}
	fields, ok := jsonFields(line)
	if !ok {
		fields, ok = textFields(string(line))
	}
	if !ok {
		r.Level = plainLevel
		r.Message = cleanMessage(string(line), &r.Truncated)
		return r, true
	}
	r.Level = slog.LevelInfo
	if v, found := fields["level"]; found {
		if s, isString := v.(string); isString {
			if level, valid := ParseLevel(s); valid {
				r.Level = level
			}
		} else if n, isNumber := v.(json.Number); isNumber {
			if i, err := n.Int64(); err == nil {
				r.Level = slog.Level(i)
			}
		}
		delete(fields, "level")
	}
	if v, found := fields["time"]; found {
		if s, isString := v.(string); isString {
			if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
				r.Time = t
				delete(fields, "time")
			}
		}
	}
	if v, found := fields["msg"]; found {
		r.Message = cleanMessage(stringOf(v), &r.Truncated)
		delete(fields, "msg")
	}
	r.Attrs = cleanAttrs(fields, &r.Truncated)
	return r, true
}

func jsonFields(line []byte) (map[string]any, bool) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var fields map[string]any
	if err := decoder.Decode(&fields); err != nil || decoder.More() {
		return nil, false
	}
	return fields, fields != nil
}

// textFields parses slog.TextHandler output. It requires a "level" and a
// "msg" key so ordinary prose containing '=' stays plain text.
func textFields(line string) (map[string]any, bool) {
	fields := map[string]any{}
	rest := strings.TrimSpace(line)
	for rest != "" {
		eq := strings.IndexByte(rest, '=')
		if eq <= 0 || strings.ContainsAny(rest[:eq], " \t\"") {
			return nil, false
		}
		key := rest[:eq]
		rest = rest[eq+1:]
		var value string
		if strings.HasPrefix(rest, `"`) {
			quoted, err := strconv.QuotedPrefix(rest)
			if err != nil {
				return nil, false
			}
			value, _ = strconv.Unquote(quoted)
			rest = rest[len(quoted):]
		} else {
			end := strings.IndexAny(rest, " \t")
			if end < 0 {
				end = len(rest)
			}
			value, rest = rest[:end], rest[end:]
		}
		fields[key] = value
		rest = strings.TrimLeft(rest, " \t")
	}
	_, hasLevel := fields["level"]
	_, hasMsg := fields["msg"]
	return fields, hasLevel && hasMsg
}

func stringOf(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case nil:
		return ""
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}

// Clean removes escape sequences and control characters from s, keeping
// newlines and tabs when multiline is true.
func Clean(s string, multiline bool) string {
	if strings.IndexByte(s, '\x1b') >= 0 {
		s = ansi.StripSequences(s)
	}
	return strings.Map(func(r rune) rune {
		if multiline && (r == '\n' || r == '\t') {
			return r
		}
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

func cleanMessage(s string, truncated *bool) string {
	s = strings.TrimSpace(Clean(strings.ReplaceAll(s, "\n", " "), false))
	return cut(s, MaxMessage, truncated)
}

func cut(s string, limit int, truncated *bool) string {
	if len(s) <= limit {
		return s
	}
	*truncated = true
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit] + "…"
}

func cleanAttrs(fields map[string]any, truncated *bool) map[string]any {
	if len(fields) == 0 {
		return nil
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make(map[string]any, min(len(keys), MaxAttrs))
	budget := MaxAttrsBytes
	for _, k := range keys {
		if len(out) == MaxAttrs {
			*truncated = true
			break
		}
		key := cut(Clean(k, false), MaxKey, truncated)
		if key == "" {
			continue
		}
		value := cleanValue(fields[k], 0, truncated)
		size, _ := json.Marshal(value)
		if len(size)+len(key)+4 > budget {
			*truncated = true
			continue
		}
		budget -= len(size) + len(key) + 4
		out[key] = value
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cleanValue(v any, depth int, truncated *bool) any {
	switch v := v.(type) {
	case string:
		return cut(Clean(v, true), MaxStringValue, truncated)
	case map[string]any:
		if depth >= 4 {
			*truncated = true
			return "…"
		}
		out := make(map[string]any, len(v))
		for k, inner := range v {
			out[cut(Clean(k, false), MaxKey, truncated)] = cleanValue(inner, depth+1, truncated)
		}
		return out
	case []any:
		if depth >= 4 {
			*truncated = true
			return "…"
		}
		out := make([]any, len(v))
		for i, inner := range v {
			out[i] = cleanValue(inner, depth+1, truncated)
		}
		return out
	default:
		return v
	}
}
