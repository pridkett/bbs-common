package terminal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

type ContextWriter interface {
	WriteContext(context.Context, []byte) (int, error)
}

// ErrOutput marks an actual connection write failure. A canceled context before
// writing is different: it need not damage an otherwise responsive transport.
var ErrOutput = errors.New("terminal connection output failed")

// WriteContext requires a connection or an explicitly cancellable writer. A
// goroutine around arbitrary io.Writer.Write cannot cancel it without leaking.
func WriteContext(ctx context.Context, w io.Writer, p []byte) (int, error) {
	if out, ok := w.(ContextWriter); ok {
		return out.WriteContext(ctx, p)
	}
	if conn, ok := w.(net.Conn); ok {
		return WriteConnContext(ctx, conn, p)
	}
	return 0, fmt.Errorf("terminal output does not support cancellation")
}

// WriteConnContext is called by transport wrappers with their underlying conn,
// so a wrapper's normal per-write deadline cannot replace this context's limit.
func WriteConnContext(ctx context.Context, conn net.Conn, p []byte) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	deadline := time.Now().Add(10 * time.Second)
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	if err := conn.SetWriteDeadline(deadline); err != nil {
		return 0, fmt.Errorf("%w: %w", ErrOutput, err)
	}
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { _ = conn.SetWriteDeadline(time.Now()); close(stopped) })
	defer func() {
		if !stop() {
			<-stopped
		}
		_ = conn.SetWriteDeadline(time.Time{})
	}()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	n, err := conn.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	if ctx.Err() != nil {
		if err != nil {
			return n, fmt.Errorf("%w: %w", ErrOutput, ctx.Err())
		}
		return n, ctx.Err()
	}
	if end, ok := ctx.Deadline(); err != nil && ok && !time.Now().Before(end) {
		return n, fmt.Errorf("%w: %w", ErrOutput, context.DeadlineExceeded)
	}
	if err != nil {
		return n, fmt.Errorf("%w: %w", ErrOutput, err)
	}
	return n, err
}
