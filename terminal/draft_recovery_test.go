package terminal

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestEditLineReturnsRecoverableTextOnDisconnect(t *testing.T) {
	for _, tc := range []struct {
		initial string
		secret  bool
		limit   int
		want    string
	}{{"Interrupted 世界", false, 100, "Interrupted 世界"}, {"secret", true, 100, ""}, {strings.Repeat("x", 101), false, 100, ""}} {
		in := make(chan byte, len(tc.initial))
		for _, b := range []byte(tc.initial) {
			in <- b
		}
		close(in)
		c := Console{In: in, Out: new(bytes.Buffer), Profile: Profile{Cols: 80, Rows: 25}}
		var got string
		var e error
		if tc.secret {
			got, e = c.Line(context.Background(), "Password:", tc.limit, true, nil)
		} else {
			got, e = c.EditLine(context.Background(), "Draft:", "", tc.limit, nil)
		}
		if !errors.Is(e, io.EOF) || got != tc.want {
			t.Fatalf("got%q want%q error%v", got, tc.want, e)
		}
	}
}
