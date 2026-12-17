package doorlog

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// Options configures Open. The zero value is usable.
type Options struct {
	// Fallback is the file that receives JSON lines when the host gave no
	// log descriptor, as when a door runs from a shell. It is created with
	// mode 0600 and appended to. Empty discards records instead.
	Fallback string
	// Level overrides AFTERBAUD_LOG_LEVEL. Nil uses the environment, then INFO.
	Level slog.Leveler
	// QueueSize is how many records may wait for the descriptor before new
	// ones are dropped. Zero means 1024.
	QueueSize int
	// AddSource adds the caller's file and line to each record.
	AddSource bool
	// Getenv replaces os.Getenv, for tests.
	Getenv func(string) string
}

// Open returns a logger that sends JSON records to the host's log pipe,
// to the fallback file, or nowhere. It never blocks the caller: records
// wait in a bounded queue, and when the queue is full they are dropped and
// counted. The next record that gets through is preceded by a WARN record
// carrying "dropped". A broken pipe (the host went away) silently discards.
//
// The returned function flushes what is queued, waiting at most a second,
// and closes the descriptor. Call it once before the door exits.
func Open(opt Options) (*slog.Logger, func() error) {
	logger, w := OpenWriter(opt)
	if w == nil {
		return logger, func() error { return nil }
	}
	return logger, w.Close
}

// OpenWriter is Open for callers that also want to Flush: it returns the
// Writer behind the logger, or nil when records are discarded.
func OpenWriter(opt Options) (*slog.Logger, *Writer) {
	getenv := opt.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	var level slog.Leveler = LevelFromEnv(getenv, slog.LevelInfo)
	if opt.Level != nil {
		level = opt.Level
	}
	out, setupErr := openOutput(getenv, opt.Fallback)
	handlerOptions := &slog.HandlerOptions{Level: level, AddSource: opt.AddSource}
	if out == nil {
		return slog.New(slog.DiscardHandler), nil
	}
	w := NewWriter(out, opt.QueueSize)
	logger := slog.New(slog.NewJSONHandler(w, handlerOptions))
	if setupErr != nil {
		logger.Warn("door log setup", "error", setupErr.Error())
	}
	return logger, w
}

func openOutput(getenv func(string) string, fallback string) (io.WriteCloser, error) {
	fd, err := fdFromEnv(getenv)
	if err == nil && fd >= 0 {
		if f := os.NewFile(uintptr(fd), "afterbaud-log"); f != nil {
			return f, nil
		}
	}
	if fallback == "" {
		return nil, err
	}
	if dir := filepath.Dir(fallback); dir != "." {
		_ = os.MkdirAll(dir, 0o700)
	}
	f, openErr := os.OpenFile(fallback, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if openErr != nil {
		return nil, openErr
	}
	return f, err
}

// Writer queues whole lines for a destination that may be slow or gone.
// Each Write call is one record; slog's handlers write a record per call.
// Write never blocks and never fails.
type Writer struct {
	out     io.WriteCloser
	queue   chan []byte
	done    chan struct{}
	dropped atomic.Uint64
	pending atomic.Int64
	once    sync.Once
	mu      sync.RWMutex
	closed  bool
}

// NewWriter starts a Writer in front of out with room for size queued lines
// (1024 when size is zero or less).
func NewWriter(out io.WriteCloser, size int) *Writer {
	if size <= 0 {
		size = 1024
	}
	w := &Writer{out: out, queue: make(chan []byte, size), done: make(chan struct{})}
	go w.run()
	return w
}

// Write queues a copy of p. Lines longer than MaxLine are cut, which makes
// them invalid JSON; the host then stores the text as it arrived.
func (w *Writer) Write(p []byte) (int, error) {
	n := len(p)
	line := p
	if len(line) > MaxLine+1 {
		line = append(append([]byte(nil), line[:MaxLine]...), '\n')
	} else {
		line = append([]byte(nil), line...)
		if len(line) == 0 || line[len(line)-1] != '\n' {
			line = append(line, '\n')
		}
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		w.dropped.Add(1)
		return n, nil
	}
	w.pending.Add(1)
	select {
	case w.queue <- line:
	default:
		w.pending.Add(-1)
		w.dropped.Add(1)
	}
	return n, nil
}

// Flush waits until every queued record has been written, or until timeout
// passes, and reports whether the queue drained. The Writer stays open.
// A door calls it when the caller hangs up, so records reach the host even
// if the process is killed soon after.
func (w *Writer) Flush(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for w.pending.Load() > 0 {
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(2 * time.Millisecond)
	}
	return true
}

// Dropped reports how many records have been dropped so far.
func (w *Writer) Dropped() uint64 { return w.dropped.Load() }

func (w *Writer) run() {
	defer close(w.done)
	var reported uint64
	broken := false
	for line := range w.queue {
		w.write(line, &reported, &broken)
		w.pending.Add(-1)
	}
}

func (w *Writer) write(line []byte, reported *uint64, broken *bool) {
	if *broken {
		return
	}
	if lost := w.dropped.Load(); lost > *reported {
		notice, _ := json.Marshal(map[string]any{
			"time": time.Now().Format(time.RFC3339Nano), "level": "WARN",
			"msg": "door log records dropped", "dropped": lost - *reported,
		})
		if _, err := w.out.Write(append(notice, '\n')); err != nil {
			*broken = true
			return
		}
		*reported = lost
	}
	if _, err := w.out.Write(line); err != nil {
		*broken = true
	}
}

// Close stops accepting records, writes what is queued (waiting at most a
// second) and closes the destination.
func (w *Writer) Close() error {
	var err error
	w.once.Do(func() {
		w.mu.Lock()
		w.closed = true
		close(w.queue)
		w.mu.Unlock()
		select {
		case <-w.done:
		case <-time.After(time.Second):
		}
		err = w.out.Close()
	})
	return err
}
