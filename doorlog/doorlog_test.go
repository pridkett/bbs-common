package doorlog

import (
	"bufio"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseLevel(t *testing.T) {
	for in, want := range map[string]slog.Level{
		"debug": slog.LevelDebug, "INFO": slog.LevelInfo, "Warning": slog.LevelWarn,
		"error": slog.LevelError, "ERROR+2": slog.LevelError + 2, "INFO-4": slog.LevelDebug, "8": slog.LevelError,
	} {
		got, ok := ParseLevel(in)
		if !ok || got != want {
			t.Errorf("ParseLevel(%q) = %v, %v; want %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "loud", "ERROR+x"} {
		if _, ok := ParseLevel(in); ok {
			t.Errorf("ParseLevel(%q) accepted", in)
		}
	}
	if LevelName(slog.LevelWarn+1) != "warn" || LevelName(slog.LevelDebug) != "debug" {
		t.Error("LevelName does not round down to named levels")
	}
}

func TestParseJSONLine(t *testing.T) {
	r, ok := ParseLine([]byte(`{"time":"2026-12-14T20:31:07.412-05:00","level":"WARN","msg":"maintenance \u001b[31mskipped\u001b[0m","player":"Sledge","n":3,"g":{"a":"x\ny"}}`+"\n"), slog.LevelInfo)
	if !ok || r.Level != slog.LevelWarn || r.Message != "maintenance skipped" {
		t.Fatalf("record = %+v", r)
	}
	if r.Time.IsZero() || r.Time.Minute() != 31 {
		t.Errorf("time = %v", r.Time)
	}
	if r.Attrs["player"] != "Sledge" || r.Attrs["n"] != json.Number("3") {
		t.Errorf("attrs = %#v", r.Attrs)
	}
	if g := r.Attrs["g"].(map[string]any); g["a"] != "x\ny" {
		t.Errorf("nested attr lost its newline: %#v", g)
	}
}

func TestParseTextAndPlainLines(t *testing.T) {
	r, ok := ParseLine([]byte(`time=2026-12-14T20:31:07.412-05:00 level=ERROR msg="save failed" path=/w/x.dat`), slog.LevelInfo)
	if !ok || r.Level != slog.LevelError || r.Message != "save failed" || r.Attrs["path"] != "/w/x.dat" {
		t.Fatalf("text record = %+v", r)
	}
	r, ok = ParseLine([]byte("Sorry, the world isn't reset: a=b\x07"), slog.LevelWarn)
	if !ok || r.Level != slog.LevelWarn || r.Message != "Sorry, the world isn't reset: a=b" || r.Attrs != nil {
		t.Fatalf("plain record = %+v", r)
	}
	r, ok = ParseLine([]byte(`{"msg":"no level"}`), slog.LevelError)
	if !ok || r.Level != slog.LevelInfo {
		t.Fatalf("json without level = %+v", r)
	}
	if _, ok = ParseLine([]byte("  \r\n"), slog.LevelInfo); ok {
		t.Fatal("blank line parsed")
	}
}

func TestParseLimits(t *testing.T) {
	fields := map[string]any{"msg": strings.Repeat("m", MaxMessage+10)}
	for i := range MaxAttrs + 5 {
		fields["k"+strconv.Itoa(i)] = i
	}
	line, _ := json.Marshal(fields)
	r, ok := ParseLine(line, slog.LevelInfo)
	if !ok || !r.Truncated || len(r.Attrs) != MaxAttrs || len(r.Message) > MaxMessage+len("…") {
		t.Fatalf("limits not applied: truncated=%v attrs=%d msg=%d", r.Truncated, len(r.Attrs), len(r.Message))
	}
}

type slowCloser struct {
	mu      sync.Mutex
	lines   []string
	release chan struct{}
}

func (s *slowCloser) Write(p []byte) (int, error) {
	<-s.release
	s.mu.Lock()
	s.lines = append(s.lines, string(p))
	s.mu.Unlock()
	return len(p), nil
}
func (s *slowCloser) Close() error { return nil }

func TestWriterDropsWhenFullAndReports(t *testing.T) {
	out := &slowCloser{release: make(chan struct{})}
	w := NewWriter(out, 2)
	start := time.Now()
	for i := range 50 {
		_, _ = w.Write([]byte(`{"msg":"` + strconv.Itoa(i) + `"}` + "\n"))
	}
	if time.Since(start) > time.Second {
		t.Fatal("Write blocked on a stalled destination")
	}
	if w.Dropped() == 0 {
		t.Fatal("nothing dropped from a full queue")
	}
	close(out.release)
	if !w.Flush(time.Second) {
		t.Fatal("queue did not drain")
	}
	_, _ = w.Write([]byte(`{"msg":"after"}`))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(out.lines, "")
	if !strings.Contains(joined, `"dropped":`) || !strings.Contains(joined, `"after"`) {
		t.Fatalf("no drop notice before later records:\n%s", joined)
	}
}

func TestOpenWritesToDescriptor(t *testing.T) {
	r, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	env := map[string]string{EnvFD: strconv.Itoa(int(wr.Fd())), EnvLevel: "warn", EnvFormat: Format}
	logger, closeLog := Open(Options{Getenv: func(k string) string { return env[k] }})
	logger.Info("skipped below level")
	logger.Warn("world locked", "player", "Sledge")
	if err := closeLog(); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(r)
	if !scanner.Scan() {
		t.Fatal("no line written")
	}
	rec, _ := ParseLine(scanner.Bytes(), slog.LevelInfo)
	if rec.Message != "world locked" || rec.Level != slog.LevelWarn || rec.Attrs["player"] != "Sledge" {
		t.Fatalf("record = %+v", rec)
	}
	if scanner.Scan() {
		t.Fatalf("unexpected extra line %q", scanner.Text())
	}
}

func TestOpenFallsBackToFileOrDiscards(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "door.log")
	logger, closeLog := Open(Options{Fallback: path, Getenv: func(string) string { return "" }})
	logger.Info("local run")
	if err := closeLog(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "local run") {
		t.Fatalf("fallback = %q, %v", data, err)
	}
	logger, closeLog = Open(Options{Getenv: func(string) string { return "" }})
	if logger.Enabled(t.Context(), slog.LevelError) {
		t.Error("logger without a destination reports enabled")
	}
	_ = closeLog()
}

func TestFlushWaitsForQueuedRecords(t *testing.T) {
	out := &slowCloser{release: make(chan struct{})}
	w := NewWriter(out, 8)
	for i := range 5 {
		_, _ = w.Write([]byte(`{"msg":"` + strconv.Itoa(i) + `"}`))
	}
	if w.Flush(20 * time.Millisecond) {
		t.Fatal("Flush reported done while the destination was stalled")
	}
	close(out.release)
	if !w.Flush(time.Second) {
		t.Fatal("Flush timed out after the destination resumed")
	}
	out.mu.Lock()
	n := len(out.lines)
	out.mu.Unlock()
	if n != 5 {
		t.Fatalf("wrote %d lines before Flush returned, want 5", n)
	}
	_, _ = w.Write([]byte(`{"msg":"still open"}`))
	_ = w.Close()
}

func TestOpenWriterNilWithoutDestination(t *testing.T) {
	if _, w := OpenWriter(Options{Getenv: func(string) string { return "" }}); w != nil {
		t.Fatal("OpenWriter returned a Writer with no destination")
	}
}

func TestEnvironment(t *testing.T) {
	got := strings.Join(Environment(3, slog.LevelDebug), " ")
	if got != "RENEGADE_LOG_FD=3 RENEGADE_LOG_LEVEL=debug RENEGADE_LOG_FORMAT=jsonl-1" {
		t.Fatal(got)
	}
}

func TestAfterbaudPipeOverridesLegacySettings(t *testing.T) {
	env := map[string]string{"AFTERBAUD_LOG_FD": "4", "AFTERBAUD_LOG_FORMAT": Format, "AFTERBAUD_LOG_LEVEL": "warn", EnvFD: "3", EnvLevel: "debug"}
	get := func(key string) string { return env[key] }
	fd, err := fdFromEnv(get)
	if err != nil || fd != 4 || LevelFromEnv(get, slog.LevelInfo) != slog.LevelWarn {
		t.Fatalf("unexpected log settings: fd=%d err=%v", fd, err)
	}
}
