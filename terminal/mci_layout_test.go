package terminal

import (
	"strings"
	"testing"
)

func TestMCITokenFieldAlignment(t *testing.T) {
	for _, tc := range []struct{ template, value, want string }{
		{"[%UN{8]", "Alice", "[Alice   ]"},
		{"[%UN}8]", "Alice", "[   Alice]"},
		{"[%UN#8]", "Alice", "[  Alice ]"},
		{"[%UN{3]", "Alice", "[Ali]"},
		{"[%UN}3]", "Alice", "[Ali]"},
		{"[%UN#3]", "Alice", "[Alice]"},
		{"[%uN{6]", "界ab", "[界ab  ]"},
		{"[%UN}3]", "界ab", "[界a]"},
		{"[%UN#7]", "界ab", "[  界ab ]"},
		{"%UN{0X", "Alice", "AliceX"},
		{"%UN{000", "Alice", "Alice0"},
		{"[%UN}5]", "", "[     ]"},
		{"%ZZ{8", "Alice", "%ZZ{8"},
		{"%UN{", "Alice", "Alice{"},
	} {
		got := Render(tc.template, RenderContext{Tokens: map[string]string{"UN": tc.value}})
		if got != tc.want {
			t.Fatalf("%q value%q => %q, want %q", tc.template, tc.value, got, tc.want)
		}
	}
}
func TestMCIFormattedValuesRemainLiteral(t *testing.T) {
	c := RenderContext{Tokens: map[string]string{"UN": "|12%CL\x1b[2J"}}
	got := RenderScreen("[%UN{20]|09X", c)
	if strings.Contains(got, Clear) || strings.Count(got, "\x1b[") != 1 || !strings.Contains(got, "|12%CL[2J") || !strings.HasSuffix(got, Attribute(9)+"X") {
		t.Fatalf("reinterpreted value: %q", got)
	}
}
func TestMCIScreenControlsAndCoordinates(t *testing.T) {
	c := RenderContext{Profile: Profile{Cols: 80, Rows: 43}}
	for _, tc := range []struct{ template, want string }{
		{"%CLhello%LFworld", Clear + "hello\r\nworld"},
		{"%xy05;40%", "\x1b[40;5H"},
		{"%XY00;43%", "\x1b[43d"},
		{"%XY80;00%", "\x1b[80G"},
		{"%XY99;05%", "\x1b[5d"},
		{"%XY04;99%", "\x1b[4G"},
		{"%XY00;00%", ""},
		{"a\tb", "a     b"},
	} {
		if got := RenderScreen(tc.template, c); got != tc.want {
			t.Fatalf("%q => %q want%q", tc.template, got, tc.want)
		}
		if got := Render(tc.template, c); got != tc.template {
			t.Fatalf("inline context ran screen action: %q", got)
		}
	}
	if got := RenderScreen("%XY05;40%", RenderContext{}); got != "\x1b[5G" {
		t.Fatalf("default80x25 bounds: %q", got)
	}
	c.NoColor = true
	if got := RenderScreen("|12%CL", c); got != Clear {
		t.Fatalf("no-color screen action: %q", got)
	}
}
func TestMCIMalformedLayoutRemainsLiteral(t *testing.T) {
	for _, s := range []string{"%XY", "%XY0;01%", "%XYab;10%", "%XY05;1%", "%XY05:10%", "%XY05;10", "%XX05;10%", "%XY-1;05%"} {
		if got := RenderScreen(s, RenderContext{}); got != s {
			t.Fatalf("malformed layout %q => %q", s, got)
		}
	}
}
