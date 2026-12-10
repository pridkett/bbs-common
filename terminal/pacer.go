package terminal

import (
	"context"
	"io"

	"github.com/pridkett/bbs-common/pacer"
)

// BitsPerCharacter is the cost of one character on a simulated 8N1 modem line.
const BitsPerCharacter = pacer.BitsPerCharacter

// Pacer delivers a connection's output at the caller's simulated modem speed
// (see bbs-common/pacer). It wraps the connection once, so menus, ANSI
// screens, Kitty images and relayed door output share one line rate. A rate
// of zero is a direct pass-through.
type Pacer struct {
	*pacer.Pacer
	out io.Writer
}

// NewPacer paces writes to out, counting UTF-8 sequences as characters. Plain
// Write calls wait under base, normally the call's context, so a hang-up ends
// any wait.
func NewPacer(base context.Context, out io.Writer) *Pacer {
	return &Pacer{Pacer: pacer.New(base, out, pacer.UTF8), out: out}
}

// WriteContext sends b at the current rate. Both the waits and each slice's
// transport write stop when ctx ends.
func (p *Pacer) WriteContext(ctx context.Context, b []byte) (int, error) {
	return p.WriteFunc(ctx, b, func(ctx context.Context, chunk []byte) (int, error) { return WriteContext(ctx, p.out, chunk) })
}
