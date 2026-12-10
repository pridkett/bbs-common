package kitty

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func TestKittyProbePreservesKeysAndFiltersReplies(t *testing.T) {
	for _, tt := range []struct {
		name, response string
		want, late     bool
	}{
		{"supported", kittyReply + ";OK\x1b\\\x1b[?1;2c", true, false},
		{"DA only", "\x1b[?62;22c", false, true},
		{"query rejected", kittyReply + ";EINVAL:bad format\x1b\\\x1b[?1;2c", false, false},
		{"no reply", "", false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			server, client := net.Pipe()
			defer server.Close()
			defer client.Close()
			_ = client.SetDeadline(time.Now().Add(3 * time.Second))
			keys, probe := Input(ctx, pump(ctx, server))
			result := make(chan bool, 1)
			go func() {
				got, err := probe.Detect(ctx, server)
				if err != nil {
					t.Error(err)
				}
				result <- got
			}()
			query := make([]byte, len(kittyQuery))
			if _, err := io.ReadFull(client, query); err != nil || string(query) != kittyQuery {
				t.Fatalf("query = %q (%v)", query, err)
			}
			// Keep ordinary typing, navigation, and a standalone Escape.
			for _, b := range []byte("x\x1b[A\x1b" + tt.response) {
				if _, err := client.Write([]byte{b}); err != nil {
					t.Fatal(err)
				}
			}
			if got := <-result; got != tt.want {
				t.Fatalf("support = %t, want %t", got, tt.want)
			}
			if tt.late {
				if _, err := io.WriteString(client, kittyReply+";OK\x1b\\"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := io.WriteString(client, "y"); err != nil {
				t.Fatal(err)
			}
			for _, want := range []byte("x\x1b[A\x1by") {
				select {
				case got := <-keys:
					if got != want {
						t.Fatalf("key = %q, want %q", got, want)
					}
				case <-ctx.Done():
					t.Fatal("missing key")
				}
			}
		})
	}
}

func pump(ctx context.Context, r io.Reader) <-chan byte {
	out := make(chan byte, 4096)
	go func() {
		defer close(out)
		var b [1]byte
		for {
			if _, err := r.Read(b[:]); err != nil {
				return
			}
			select {
			case out <- b[0]:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

func TestDetectAudioReadsCapabilitiesAndKeepsKeys(t *testing.T) {
	const caps = "OK;V=1,r=44100|48000,c=1|2,s=raw/s16le|ogg/opus,x=rg-mix-1"
	for _, tt := range []struct {
		name, response, want string
	}{
		{"supported", audioReply + ";" + caps + "\x1b\\\x1b[?62;22c", caps},
		{"DA only", "\x1b[?62;22c", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			server, client := net.Pipe()
			defer server.Close()
			defer client.Close()
			_ = client.SetDeadline(time.Now().Add(3 * time.Second))
			keys, probe := Input(ctx, pump(ctx, server))
			result := make(chan string, 1)
			go func() {
				got, err := probe.DetectAudio(ctx, server)
				if err != nil {
					t.Error(err)
				}
				result <- got
			}()
			query := make([]byte, len(audioQuery))
			if _, err := io.ReadFull(client, query); err != nil || string(query) != audioQuery {
				t.Fatalf("query = %q (%v)", query, err)
			}
			if _, err := io.WriteString(client, "x"+tt.response+"y"); err != nil {
				t.Fatal(err)
			}
			if got := <-result; got != tt.want {
				t.Fatalf("reply = %q, want %q", got, tt.want)
			}
			for _, want := range []byte("xy") {
				select {
				case got := <-keys:
					if got != want {
						t.Fatalf("key = %q, want %q", got, want)
					}
				case <-ctx.Done():
					t.Fatal("missing key")
				}
			}
		})
	}
}
