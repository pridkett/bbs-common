package kitty

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// probeID is the image ID reserved for Probe's query.
const probeID = 31

var (
	kittyQuery = Query(probeID) + "\x1b[c"
	// kittyReply starts every reply to the probe's image. Replies to frame
	// and animation commands add keys such as ",r=1" before the ";".
	kittyReply = "\x1b_Gi=31"

	// audioQuery asks for Terminal Audio Protocol support, with the same
	// Device Attributes sentinel, and audioReply starts its answer.
	audioQuery = "\x1b_Aa=q\x1b\\\x1b[c"
	audioReply = "\x1b_Aa=q"

	// replyPrefixes start the replies the filter keeps out of keystrokes,
	// even when they arrive late.
	replyPrefixes = [...]string{kittyReply, audioReply}
)

const primaryDA = "\x1b[?"

// ContextWriter is an output whose writes can be cancelled.
type ContextWriter interface {
	WriteContext(ctx context.Context, p []byte) (int, error)
}

// Probe demultiplexes Kitty graphics and Terminal Audio Protocol replies from
// a caller's input stream, so the same stream can carry keystrokes for menus
// and games. Once queried, even a late reply cannot become keystrokes.
type Probe struct {
	attempt atomic.Pointer[kittyAttempt]
	done    chan struct{}
}

type kittyAttempt struct {
	deadline time.Time
	prefix   string        // the reply this attempt waits for
	replies  chan string   // the whole reply, or "" for Device Attributes only
	answered chan struct{} // closed by the Device Attributes reply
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
	return p.askOK(ctx, out, kittyQuery)
}

// DetectAudio asks for Terminal Audio Protocol support, waiting up to a
// second, and returns the reply after "a=q;", such as
// "OK;V=1,r=44100|48000,c=1|2,s=raw/s16le". It returns "" when the terminal
// answered only Device Attributes or not at all. tap.ParseQueryReply turns
// the reply into a capability.
func (p *Probe) DetectAudio(ctx context.Context, out io.Writer) (string, error) {
	reply, err := p.ask(ctx, out, audioQuery, audioReply)
	if err != nil || reply == "" {
		return "", err
	}
	return strings.TrimSuffix(reply[len(audioReply)+1:], "\x1b\\"), nil
}

// ErrNoAnswer reports that the terminal did not answer Sync in time.
var ErrNoAnswer = errors.New("kitty: terminal did not answer")

// Sync asks for primary Device Attributes and waits up to a second for the
// answer. Terminals answer in order, so the answer means the terminal has
// parsed everything written before it, such as a frame's images. It returns
// the round trip from the request's write. A successful write alone only
// means the bytes left this process, so measure input-to-visible latency
// from the input event to Sync's return, not to the write.
func (p *Probe) Sync(ctx context.Context, out io.Writer) (time.Duration, error) {
	start := time.Now()
	if _, err := p.ask(ctx, out, "\x1b[c", kittyReply); err != nil {
		return 0, err
	}
	select {
	case <-p.attempt.Load().answered:
		return time.Since(start), nil
	default:
		return 0, ErrNoAnswer
	}
}

// FrameCapabilities reports Kitty features beyond placing images, verified by
// DetectFrames. Callers keep their portable path when a field is false.
type FrameCapabilities struct {
	// Edit is set when the terminal edits stored frames (a=f with r=) and
	// copies rectangles between them (a=c), repainting visible placements.
	Edit bool `json:"edit,omitempty"`
	// Animate is set when the terminal also plays frames itself (a=a).
	Animate bool `json:"animate,omitempty"`
}

// DetectFrames asks a terminal that passed Detect whether it edits and
// animates stored images. It edits a one-pixel probe image in place, then
// stops its animation, and frees the image. Each step waits up to a second.
func (p *Probe) DetectFrames(ctx context.Context, out io.Writer) (FrameCapabilities, error) {
	var caps FrameCapabilities
	id := strconv.Itoa(probeID)
	upload := "\x1b_Ga=t,i=" + id + ",s=1,v=1,f=24,t=d,q=2;AAAA\x1b\\"
	edit := "\x1b_Ga=f,i=" + id + ",r=1,x=0,y=0,s=1,v=1,f=24,X=1;AAAA\x1b\\"
	stop := "\x1b_Ga=a,i=" + id + ",s=1\x1b\\"
	free := Delete(probeID, "I", 0)
	var err error
	if caps.Edit, err = p.askOK(ctx, out, upload+edit+"\x1b[c"); err != nil || !caps.Edit {
		_, _ = writeContext(ctx, out, []byte(free))
		return FrameCapabilities{}, err
	}
	caps.Animate, err = p.askOK(ctx, out, stop+free+"\x1b[c")
	return caps, err
}

// askOK asks a Kitty query and reports whether the probe image's reply was OK.
func (p *Probe) askOK(ctx context.Context, out io.Writer, query string) (bool, error) {
	reply, err := p.ask(ctx, out, query, kittyReply)
	return reply != "" && replyOK(reply), err
}

// ask writes query, which must end with a primary Device Attributes request,
// and returns the reply that starts with prefix, or "" if the terminal
// answered only Device Attributes. It returns once the terminal has answered
// both, so a late Device Attributes reply cannot end the next check.
func (p *Probe) ask(ctx context.Context, out io.Writer, query, prefix string) (string, error) {
	check, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	end, _ := check.Deadline()
	attempt := &kittyAttempt{deadline: end, prefix: prefix, replies: make(chan string, 1), answered: make(chan struct{})}
	p.attempt.Store(attempt)
	n, err := writeContext(check, out, []byte(query))
	if err != nil {
		return "", err
	}
	if n != len(query) {
		return "", io.ErrShortWrite
	}
	select {
	case reply := <-attempt.replies:
		if reply != "" {
			// Terminals answer in order, so Device Attributes follows.
			select {
			case <-attempt.answered:
			case <-p.done:
			case <-check.Done():
			}
		}
		return reply, nil
	case <-p.done:
		return "", io.EOF
	case <-check.Done():
		return "", ctx.Err()
	}
}

// probeReply reports whether seq can still be, or is, a probe reply.
func probeReply(seq string) bool {
	for _, prefix := range replyPrefixes {
		if replyFor(seq, prefix) {
			return true
		}
	}
	return false
}

// replyFor reports whether seq can still be, or is, a reply starting with
// prefix: the prefix, then "," or ";" so that IDs such as 310 stay keystrokes.
func replyFor(seq, prefix string) bool {
	if len(seq) <= len(prefix) {
		return strings.HasPrefix(prefix, seq)
	}
	return strings.HasPrefix(seq, prefix) && (seq[len(prefix)] == ';' || seq[len(prefix)] == ',')
}

// heldReply returns the prefix of the probe reply that seq has started, or
// "" if seq is not yet past a reply prefix.
func heldReply(seq string) string {
	for _, prefix := range replyPrefixes {
		if len(seq) > len(prefix) && replyFor(seq, prefix) {
			return prefix
		}
	}
	return ""
}

// replyOK reports whether a complete reply, ending in ESC \, accepted the command.
func replyOK(seq string) bool {
	_, status, found := strings.Cut(strings.TrimSuffix(seq, "\x1b\\"), ";")
	return found && status == "OK"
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
	reply := func(attempt *kittyAttempt, r string) {
		select {
		case attempt.replies <- r:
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
			if !isProbeReply(seq) && !send(seq) {
				return
			}
			reset()
		case b, ok := <-in:
			if !ok {
				if !isProbeReply(seq) {
					send(seq)
				}
				return
			}
			// Two consecutive Escapes can be a typed Escape immediately
			// followed by a terminal reply. Keep the second as a prefix.
			if b == 27 && len(seq) > 0 && !isProbeReply(seq) {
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
			switch held := heldReply(s); {
			case held != "":
				if len(seq) == len(held)+1 {
					timer.Reset(time.Second)
					escapeDelay = timer.C
				}
				if strings.HasSuffix(s, "\x1b\\") {
					if attempt != nil && attempt.prefix == held && time.Now().Before(attempt.deadline) {
						reply(attempt, s)
					}
					reset()
				} else if len(seq) > 256 {
					reset()
				}
			case awaitingDA && strings.HasPrefix(s, primaryDA):
				if b == 'c' && len(s) > len(primaryDA) {
					daSeen = attempt
					reply(attempt, "")
					close(attempt.answered)
					reset()
				} else if b != '?' && b != ';' && (b < '0' || b > '9') || len(seq) > 64 {
					if !send(seq) {
						return
					}
					reset()
				}
			case probeReply(s), awaitingDA && strings.HasPrefix(primaryDA, s):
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

// isProbeReply reports whether a held sequence belongs to a probe reply, so a
// truncated one is discarded instead of replayed as keystrokes.
func isProbeReply(seq []byte) bool {
	return heldReply(string(seq)) != ""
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
