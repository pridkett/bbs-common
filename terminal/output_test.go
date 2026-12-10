package terminal

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

func TestContextOutputCancelsBlockedConnectionAndClearsDeadline(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := WriteContext(ctx, server, []byte("blocked")); done <- err }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("write ignored context")
	}
	go func() { _, err := WriteContext(context.Background(), server, []byte("ok")); done <- err }()
	data := make([]byte, 2)
	if _, err := io.ReadFull(client, data); err != nil || string(data) != "ok" {
		t.Fatal(string(data), err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
