package pacer

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/pridkett/bbs-common/tap"
)

type fakeLine struct {
	clock  time.Time
	writes [][]byte
	at     []time.Time
}

func (l *fakeLine) Write(p []byte) (int, error) {
	l.writes = append(l.writes, append([]byte(nil), p...))
	l.at = append(l.at, l.clock)
	return len(p), nil
}

func (l *fakeLine) WriteContext(_ context.Context, p []byte) (int, error) { return l.Write(p) }

func pacedLine(baud int) (*Pacer, *fakeLine) {
	line := &fakeLine{clock: time.Unix(1000, 0)}
	p := New(context.Background(), line, UTF8)
	p.now = func() time.Time { return line.clock }
	p.sleep = func(ctx context.Context, d time.Duration) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		line.clock = line.clock.Add(d)
		return nil
	}
	p.SetBaudRate(baud)
	return p, line
}

func TestPacerUnlimitedPassesThrough(t *testing.T) {
	p, line := pacedLine(0)
	text := strings.Repeat("x", 10000)
	if n, err := p.Write([]byte(text)); err != nil || n != len(text) {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if len(line.writes) != 1 || line.clock != time.Unix(1000, 0) {
		t.Fatalf("unlimited output was split or delayed: %d writes, clock %v", len(line.writes), line.clock)
	}
}

func TestPacerSendsCharactersAtBaudRate(t *testing.T) {
	p, line := pacedLine(2400) // 240 characters per second.
	text := strings.Repeat("A", 480)
	if n, err := p.WriteFunc(context.Background(), []byte(text), line.WriteContext); err != nil || n != len(text) {
		t.Fatalf("WriteFunc = %d, %v", n, err)
	}
	// The last slice leaves at 2s minus one slice of line time.
	last := line.at[len(line.at)-1].Sub(time.Unix(1000, 0))
	if last < 1900*time.Millisecond || last > 2*time.Second {
		t.Fatalf("480 characters at 2400 bps finished sending at %v", last)
	}
	if got := string(bytes.Join(line.writes, nil)); got != text {
		t.Fatal("paced output changed the text")
	}
	for _, w := range line.writes {
		if len(w) > 5 {
			t.Fatalf("slice of %d characters exceeds 20 ms of line time", len(w))
		}
	}
}

func TestPacerCountsCharactersAndKeepsUTF8Whole(t *testing.T) {
	p, line := pacedLine(2400)
	text := strings.Repeat("░▒▓█", 60) // 240 characters, 720 bytes.
	if _, err := p.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if elapsed := line.at[len(line.at)-1].Sub(time.Unix(1000, 0)); elapsed > time.Second {
		t.Fatalf("240 box characters took %v; bytes were paced instead of characters", elapsed)
	}
	for _, w := range line.writes {
		if !utf8.Valid(w) {
			t.Fatalf("slice %q splits a UTF-8 sequence", w)
		}
	}
}

func TestPacerEarnsNoCreditWhileIdle(t *testing.T) {
	p, line := pacedLine(9600)
	_, _ = p.Write([]byte("hi"))
	line.clock = line.clock.Add(time.Hour)
	start := line.clock
	_, _ = p.Write([]byte(strings.Repeat("z", 960)))
	if elapsed := line.at[len(line.at)-1].Sub(start); elapsed < 900*time.Millisecond {
		t.Fatalf("a screen after an idle hour arrived in %v", elapsed)
	}
}

func TestPacerRateChangeAppliesMidWrite(t *testing.T) {
	p, line := pacedLine(300)
	calls := 0
	sleep := p.sleep
	p.sleep = func(ctx context.Context, d time.Duration) error {
		if calls++; calls == 3 {
			p.SetBaudRate(0)
		}
		return sleep(ctx, d)
	}
	text := strings.Repeat("q", 5000)
	if n, err := p.Write([]byte(text)); err != nil || n != len(text) {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if line.clock.Sub(time.Unix(1000, 0)) > time.Second {
		t.Fatalf("removing the limit did not release the remaining output")
	}
}

func TestPacerStopsWaitingWhenContextEnds(t *testing.T) {
	p, line := pacedLine(300)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p.next = p.now().Add(time.Second)
	if _, err := p.WriteFunc(ctx, []byte("late"), line.WriteContext); !errors.Is(err, context.Canceled) {
		t.Fatalf("WriteFunc error = %v", err)
	}
}

func TestCharacterSlice(t *testing.T) {
	for _, tc := range []struct {
		in          string
		limit       int
		size, chars int
	}{
		{"abcdef", 4, 4, 4},
		{"é漢x", 2, 5, 2},
		{"\x80\x80a", 1, 3, 1},
		{"ab", 5, 2, 2},
	} {
		var scan tap.Scanner
		size, chars := characterSlice([]byte(tc.in), tc.limit, UTF8, &scan)
		if size != tc.size || chars != tc.chars {
			t.Errorf("characterSlice(%q, %d) = %d, %d; want %d, %d", tc.in, tc.limit, size, chars, tc.size, tc.chars)
		}
	}
}

func TestPacerSendsAudioCuesWithoutLineTime(t *testing.T) {
	p, line := pacedLine(2400)
	cue := "\x1b_Aa=t,i=7,m=0,q=2;" + strings.Repeat("QUJD", 2400) + "\x1b\\"
	// Split the cue across writes, as a PTY read can.
	for _, part := range []string{cue[:5], cue[5:4000], cue[4000:], "ok"} {
		if _, err := p.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := line.clock.Sub(time.Unix(1000, 0)); elapsed > 200*time.Millisecond {
		t.Fatalf("a 9,600-byte audio cue took %v of line time", elapsed)
	}
	if got := string(bytes.Join(line.writes, nil)); got != cue+"ok" {
		t.Fatal("paced output changed the cue")
	}
	// Kitty images (ESC _ G) are display output and stay paced.
	_, _ = p.Write([]byte("\x1b_Ga=T;" + strings.Repeat("A", 480) + "\x1b\\"))
	if elapsed := line.clock.Sub(time.Unix(1000, 0)); elapsed < 1900*time.Millisecond {
		t.Fatalf("a 480-character Kitty payload took only %v", elapsed)
	}
}

func TestPacerCountsBytesForCP437(t *testing.T) {
	p, line := pacedLine(2400)
	p.counting = Bytes
	text := bytes.Repeat([]byte{0xb0, 0xb1, 0xb2, 0xdb}, 60) // 240 CP437 characters.
	if _, err := p.Write(text); err != nil {
		t.Fatal(err)
	}
	last := line.at[len(line.at)-1].Sub(time.Unix(1000, 0))
	if last < 900*time.Millisecond || last > time.Second {
		t.Fatalf("240 CP437 characters at 2400 bps finished sending at %v", last)
	}
}
