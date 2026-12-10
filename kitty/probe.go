package kitty

import (
	"context"
	"io"
	"strings"
	"sync/atomic"
	"time"
)

// probeID is the image ID reserved for Probe's query.
const probeID = 31

var (
	kittyQuery = Query(probeID) + "\x1b[c"
	kittyReply = "\x1b_Gi=31;"
)

const primaryDA = "\x1b[?"

// ContextWriter is an output whose writes can be cancelled.
type ContextWriter interface {
	WriteContext(ctx context.Context, p []byte) (int, error)
}

// Probe demultiplexes Kitty replies from a caller's input stream, so the same
// stream can carry keystrokes for menus and games. Once queried, even a late
// graphics reply cannot become keystrokes.
type Probe struct {
	attempt atomic.Pointer[kittyAttempt]
	done    chan struct{}
}

type kittyAttempt struct {
	deadline time.Time
	replies  chan bool
}

// Input filters in until ctx ends. Read keystrokes from the returned channel
// and call Detect on the returned Probe.
func Input(ctx context.Context, in <-chan byte) (<-chan byte, *Probe) {
	keys := make(chan byte, 4096)
	p := &Probe{done: make(chan struct{})}
	go p.filter(ctx, in, keys)
	return keys, p
}

// Detect checks for an OK reply to the direct RGB query, waiting up to a
// second. A primary Device Attributes reply ends the check early if the
// terminal ignored the graphics query. When out is a ContextWriter, the query
// write is cancelled with ctx.
func (p *Probe) Detect(ctx context.Context, out io.Writer) (bool, error) {
	check, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	end, _ := check.Deadline()
	attempt := &kittyAttempt{deadline: end, replies: make(chan bool, 1)}
	p.attempt.Store(attempt)
	n, err := writeContext(check, out, []byte(kittyQuery))
	if err != nil {
		return false, err
	}
	if n != len(kittyQuery) {
		return false, io.ErrShortWrite
	}
	select {
	case supported := <-attempt.replies:
		return supported, nil
	case <-p.done:
		return false, io.EOF
	case <-check.Done():
		return false, ctx.Err()
	}
}

func (p *Probe) filter(ctx context.Context, in <-chan byte, keys chan<- byte) {
	defer close(keys)
	defer close(p.done)
	var seq []byte
	var escapeDelay <-chan time.Time
	var timer *time.Timer
	var daSeen *kittyAttempt
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	send := func(data []byte) bool {
		for _, b := range data {
			select {
			case keys <- b:
			case <-ctx.Done():
				return false
			}
		}
		return true
	}
	reply := func(attempt *kittyAttempt, ok bool) {
		select {
		case attempt.replies <- ok:
		default:
		}
	}
	reset := func() {
		seq = seq[:0]
		escapeDelay = nil
		if timer != nil {
			timer.Stop()
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-escapeDelay:
			// Replay a lone Escape or ambiguous prefix. A truncated probe
			// reply can be discarded once its reserved ID is complete.
			if !strings.HasPrefix(string(seq), kittyReply) && !send(seq) {
				return
			}
			reset()
		case b, ok := <-in:
			if !ok {
				if !strings.HasPrefix(string(seq), kittyReply) {
					send(seq)
				}
				return
			}
			// Two consecutive Escapes can be a typed Escape immediately
			// followed by a terminal reply. Keep the second as a prefix.
			if b == 27 && len(seq) > 0 && !strings.HasPrefix(string(seq), kittyReply) {
				if !send(seq) {
					return
				}
				reset()
			}
			attempt := p.attempt.Load()
			if len(seq) == 0 {
				if b != 27 || attempt == nil {
					if !send([]byte{b}) {
						return
					}
					continue
				}
				if timer == nil {
					timer = time.NewTimer(45 * time.Millisecond)
				} else {
					timer.Reset(45 * time.Millisecond)
				}
				escapeDelay = timer.C
			}
			seq = append(seq, b)
			s := string(seq)
			awaitingDA := attempt != nil && daSeen != attempt && time.Now().Before(attempt.deadline)
			switch {
			case strings.HasPrefix(s, kittyReply):
				if len(seq) == len(kittyReply) {
					timer.Reset(time.Second)
					escapeDelay = timer.C
				}
				if strings.HasSuffix(s, "\x1b\\") {
					if attempt != nil && time.Now().Before(attempt.deadline) {
						reply(attempt, s == kittyReply+"OK\x1b\\")
					}
					reset()
				} else if len(seq) > 256 {
					reset()
				}
			case awaitingDA && strings.HasPrefix(s, primaryDA):
				if b == 'c' && len(s) > len(primaryDA) {
					daSeen = attempt
					reply(attempt, false)
					reset()
				} else if b != '?' && b != ';' && (b < '0' || b > '9') || len(seq) > 64 {
					if !send(seq) {
						return
					}
					reset()
				}
			case strings.HasPrefix(kittyReply, s), awaitingDA && strings.HasPrefix(primaryDA, s):
				// The sequence could still be a probe reply.
			default:
				if !send(seq) {
					return
				}
				reset()
			}
		}
	}
}

func writeContext(ctx context.Context, out io.Writer, b []byte) (int, error) {
	if w, ok := out.(ContextWriter); ok {
		return w.WriteContext(ctx, b)
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return out.Write(b)
}
