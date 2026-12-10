// Package pacer simulates a modem line: it delivers terminal output at a
// chosen baud rate, so callers can relive watching an ANSI screen paint at
// 2400 bps.
//
// A character costs BitsPerCharacter bits (8N1). Output is released in slices
// of about 20 ms on a virtual clock, and idle time earns no credit, so a screen
// drawn after a pause is paced too. Terminal audio cues (TAP APC sequences)
// are a side channel, not display output, and pass at full speed.
package pacer

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pridkett/bbs-common/tap"
)

// BitsPerCharacter is the cost of one character on a simulated 8N1 modem
// line: a start bit, eight data bits and a stop bit.
const BitsPerCharacter = 10

// Rates are the speeds a BBS commonly offers, in bits per second.
var Rates = []int{300, 1200, 2400, 9600, 14400, 19200, 28800, 33600, 57600, 115200}

// slice is how much line time one paced write covers. Short slices keep output
// smooth; longer ones would arrive in visible bursts.
const slice = 20 * time.Millisecond

// Counting says what one character is.
type Counting uint8

const (
	// UTF8 counts a whole UTF-8 sequence as one character, so a CP437 glyph
	// that became three bytes still costs one. Writes split only between
	// sequences.
	UTF8 Counting = iota
	// Bytes counts every byte as one character, as for raw CP437 output.
	Bytes
)

// Pacer wraps a writer. Wrap a connection once, so everything sent to the
// caller shares one line rate. A rate of zero is a direct pass-through.
type Pacer struct {
	out      io.Writer
	base     context.Context
	counting Counting
	baud     atomic.Int64

	mu    sync.Mutex // Serializes paced writes so their slices never interleave.
	next  time.Time  // When the line is free for the next slice.
	scan  tap.Scanner
	now   func() time.Time
	sleep func(context.Context, time.Duration) error
}

// New paces writes to out. Plain Write calls wait under base, normally the
// call's context, so a hang-up ends any wait. The rate starts unlimited.
func New(base context.Context, out io.Writer, counting Counting) *Pacer {
	return &Pacer{out: out, base: base, counting: counting, now: time.Now, sleep: sleepContext}
}

// SetBaudRate changes the line speed in bits per second. Zero or a negative
// value removes the limit. The change applies from the next slice, so it also
// affects a long write already in progress.
func (p *Pacer) SetBaudRate(baud int) { p.baud.Store(int64(max(0, baud))) }

// BaudRate is the current line speed; zero means unlimited.
func (p *Pacer) BaudRate() int { return int(p.baud.Load()) }

// Write sends b at the current rate.
func (p *Pacer) Write(b []byte) (int, error) {
	return p.WriteFunc(p.base, b, func(_ context.Context, chunk []byte) (int, error) { return p.out.Write(chunk) })
}

// WriteFunc sends b at the current rate through send, one slice at a time.
// Waits stop when ctx ends. Use it when the underlying transport has its own
// cancellable write.
func (p *Pacer) WriteFunc(ctx context.Context, b []byte, send func(context.Context, []byte) (int, error)) (int, error) {
	if p.BaudRate() == 0 {
		return send(ctx, b)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	written := 0
	for written < len(b) {
		baud := p.BaudRate()
		if baud == 0 {
			n, err := send(ctx, b[written:])
			return written + n, err
		}
		perSecond := float64(baud) / BitsPerCharacter
		limit := max(1, int(perSecond*slice.Seconds()))
		size, chars := characterSlice(b[written:], limit, p.counting, &p.scan)
		now := p.now()
		if p.next.Before(now) {
			p.next = now
		}
		if wait := p.next.Sub(now); wait > 0 {
			if err := p.sleep(ctx, wait); err != nil {
				return written, err
			}
		}
		n, err := send(ctx, b[written:written+size])
		written += n
		if err != nil {
			return written, err
		}
		p.next = p.next.Add(time.Duration(float64(chars) / perSecond * float64(time.Second)))
	}
	return written, nil
}

// characterSlice returns the length in bytes of the longest prefix of b that
// holds at most limit characters, and the number of characters it holds. With
// UTF8 counting, stray continuation bytes cost nothing. Audio cue bytes cost
// nothing either way.
func characterSlice(b []byte, limit int, counting Counting, scan *tap.Scanner) (size, chars int) {
	for size < len(b) {
		c := b[size]
		if !scan.Step(c) && (counting == Bytes || c&0xc0 != 0x80) {
			if chars == limit {
				break
			}
			chars++
		}
		size++
	}
	return size, chars
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
