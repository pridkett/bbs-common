package terminal

import (
	"context"

	"github.com/pridkett/bbs-common/kitty"
)

// KittyProbe demultiplexes Kitty replies on the same input stream used by the
// BBS and doors (see bbs-common/kitty). Once queried, even a late graphics
// reply cannot become keystrokes.
type KittyProbe = kitty.Probe

// KittyInput filters in until ctx ends, returning the caller's keystrokes and
// the probe that reads graphics replies from the same stream.
func KittyInput(ctx context.Context, in <-chan byte) (<-chan byte, *KittyProbe) {
	return kitty.Input(ctx, in)
}
