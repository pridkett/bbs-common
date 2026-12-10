package terminal

import (
	"context"
	"errors"
	"testing"
	"time"
)

type recordingLine struct {
	writes   []string
	canceled bool
}

func (l *recordingLine) Write(p []byte) (int, error) {
	l.writes = append(l.writes, string(p))
	return len(p), nil
}

func (l *recordingLine) WriteContext(ctx context.Context, p []byte) (int, error) {
	if ctx.Err() != nil {
		l.canceled = true
		return 0, ctx.Err()
	}
	return l.Write(p)
}

// The pacing itself is tested in bbs-common; this covers the console's
// cancellable transport writes.
func TestPacerWritesThroughTheConnection(t *testing.T) {
	line := &recordingLine{}
	p := NewPacer(context.Background(), line)
	if n, err := p.WriteContext(t.Context(), []byte("hello")); err != nil || n != 5 || len(line.writes) != 1 {
		t.Fatalf("unlimited WriteContext = %d, %v, %q", n, err, line.writes)
	}
	p.SetBaudRate(115200)
	start := time.Now()
	if _, err := p.WriteContext(t.Context(), []byte("░▒▓█")); err != nil || time.Since(start) > time.Second {
		t.Fatalf("paced WriteContext = %v after %v", err, time.Since(start))
	}
	if p.BaudRate() != 115200 {
		t.Fatalf("BaudRate = %d", p.BaudRate())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.WriteContext(ctx, []byte("late")); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled WriteContext = %v", err)
	}
}
