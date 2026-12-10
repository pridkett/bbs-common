package terminal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

func formConsole(input string, cols, rows int) (*Console, *bytes.Buffer) {
	in := make(chan byte, len(input))
	for _, b := range []byte(input) {
		in <- b
	}
	close(in)
	out := new(bytes.Buffer)
	return &Console{In: in, Out: out, Profile: Profile{Cols: cols, Rows: rows}}, out
}
func TestFormEditsUnicodeChoicesAndClearsValues(t *testing.T) {
	c, out := formConsole("New 世界\x1b[D!\t\x15\t \x13", 80, 25)
	v, err := c.Form(t.Context(), FormOptions{Title: "Edit option", Fields: []FormField{
		{ID: "label", Label: "Label", Value: "Old", Required: true, MaxBytes: 32},
		{ID: "target", Label: "Target", Value: "old target"},
		{ID: "hidden", Label: "Hidden", Value: "false", Options: []string{"false", "true"}},
	}}, nil)
	if err != nil || v["label"] != "New 世!界" || v["target"] != "" || v["hidden"] != "true" {
		t.Fatalf("values=%v err=%v", v, err)
	}
	if !strings.HasSuffix(out.String(), Reset+"\x1b[?25h") {
		t.Fatal("cursor/attributes not restored")
	}
}
func TestFormSaveCancelAndValidation(t *testing.T) {
	for _, input := range []string{"changed\x1b", "changed\t\t\r"} {
		c, _ := formConsole(input, 80, 25)
		fields := []FormField{{ID: "name", Label: "Name", Value: "original"}}
		values, err := c.Form(t.Context(), FormOptions{Fields: fields}, nil)
		if !errors.Is(err, ErrCancelled) || values != nil || fields[0].Value != "original" {
			t.Fatalf("cancel mutated values: %v %v", values, err)
		}
	}
	c, out := formConsole("\x15\x13Valid\x13", 80, 25)
	calls := 0
	v, err := c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "name", Label: "Name", Value: "before", Required: true}}, Validate: func(v FormValues) error { calls++; return nil }}, nil)
	if err != nil || v["name"] != "Valid" || calls != 1 || !strings.Contains(out.String(), "a value is required") {
		t.Fatalf("validation: %v %v calls=%d", v, err, calls)
	}
	c, _ = formConsole("x\x13\x15fixed\x13", 80, 25)
	v, err = c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "name", Label: "Name"}}, Validate: func(v FormValues) error {
		if v["name"] != "fixed" {
			return fmt.Errorf("duplicate key")
		}
		return nil
	}}, nil)
	if err != nil || v["name"] != "fixed" {
		t.Fatalf("document validation: %v %v", v, err)
	}
}
func TestFormScrollsAndLimitsUTF8Bytes(t *testing.T) {
	for _, profile := range []Profile{{Cols: 40, Rows: 20}, {Cols: 80, Rows: 25}, {Cols: 132, Rows: 43}, {Cols: 240, Rows: 100}} {
		fields := make([]FormField, 30)
		for i := range fields {
			fields[i] = FormField{ID: fmt.Sprint(i), Label: fmt.Sprintf("Field %d", i), Value: "initial"}
		}
		fields[0].MaxBytes = 7
		c, out := formConsole("世界abc"+strings.Repeat("\t", 29)+"last\t\r", profile.Cols, profile.Rows)
		v, err := c.Form(t.Context(), FormOptions{Title: "Scrolling form", Fields: fields}, nil)
		if err != nil || v["0"] != "世界a" || v["29"] != "last" {
			t.Fatalf("profile=%+v values=%v err=%v", profile, v, err)
		}
		if strings.Contains(out.String(), Clear) {
			t.Fatal("modal erased its parent screen")
		}
	}
}
func TestFormSecretAndPlainFallback(t *testing.T) {
	c, out := formConsole("new secret\x13", 80, 25)
	_, err := c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "password", Label: "Password", Value: "old secret", Secret: true}}}, nil)
	if err != nil || strings.Contains(out.String(), "secret") {
		t.Fatalf("secret exposed: %v", err)
	}
	c, out = formConsole("\r-\rY\r", 80, 25)
	c.NoANSI = true
	v, err := c.Form(t.Context(), FormOptions{Title: "Plain form", Fields: []FormField{{ID: "name", Label: "Name", Value: "Kept"}, {ID: "target", Label: "Target", Value: "Cleared"}}}, nil)
	if err != nil || v["name"] != "Kept" || v["target"] != "" || strings.Contains(out.String(), "\x1b") {
		t.Fatalf("fallback %v %v", v, err)
	}
}
func TestFormInputAndOutputFailures(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  error
	}{{"", io.EOF}, {"\x03", ErrInterrupted}, {"\x04", io.EOF}, {"\x1b[" + strings.Repeat("1", 65), ErrControlSequence}} {
		c, _ := formConsole(tc.input, 80, 25)
		v, err := c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "name", Label: "Name"}}}, nil)
		if v != nil || !errors.Is(err, tc.want) {
			t.Fatalf("values=%v err=%v want=%v", v, err, tc.want)
		}
	}
	c, _ := formConsole("", 80, 25)
	c.Out = failingFormWriter{}
	if _, err := c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "name"}}}, nil); !errors.Is(err, ErrOutput) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c, _ = formConsole("\x13", 80, 25)
	if _, err := c.Form(ctx, FormOptions{Fields: []FormField{{ID: "name"}}}, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

type failingFormWriter struct{}

func (failingFormWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

type formNotification struct{ input chan byte }

func (n formNotification) Text() string {
	for _, b := range []byte("hello\x13") {
		n.input <- b
	}
	return "Incoming page"
}
func TestFormNotificationsPreserveDraft(t *testing.T) {
	in := make(chan byte, 16)
	out := new(bytes.Buffer)
	c := Console{In: in, Out: out, Profile: Profile{Cols: 80, Rows: 25}}
	alerts := make(chan Notification, 1)
	alerts <- formNotification{in}
	v, err := c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "name", Value: "before"}}}, alerts)
	if err != nil || v["name"] != "hello" || !strings.Contains(out.String(), "Incoming page") {
		t.Fatalf("notification lost draft: %v %v", v, err)
	}
}
func TestFormEscapeTimeout(t *testing.T) {
	in := make(chan byte, 1)
	in <- 27
	c := Console{In: in, Out: io.Discard, Profile: Profile{Cols: 80, Rows: 25}}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, err := c.Form(ctx, FormOptions{Fields: []FormField{{ID: "name"}}}, nil); !errors.Is(err, ErrCancelled) {
		t.Fatal(err)
	}
}

func TestFormWindowAndMonochromeFocus(t *testing.T) {
	text, col := formWindow("ab世界cd", 5, 5)
	if text != "界cd" || col != 3 {
		t.Fatalf("window=%q cursor=%d", text, col)
	}
	c, out := formConsole("\t\x13", 40, 20)
	c.NoColor = true
	_, err := c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "name", Label: "Name", Value: "Value"}, {ID: "mode", Label: "Mode", Value: "on", Options: []string{"on", "off"}}}}, nil)
	if err != nil || !strings.Contains(out.String(), "›Mode") {
		t.Fatalf("monochrome choice focus missing: %v", err)
	}
}

func TestEmphasizedFormKeepsDistinctFrameWithoutColor(t *testing.T) {
	for _, monochrome := range []bool{false, true} {
		c, out := formConsole("1234\x13", 40, 20)
		c.NoColor = monochrome
		values, err := c.Form(t.Context(), FormOptions{
			Title: "Verify Internet email", Emphasized: true,
			Fields: []FormField{{ID: "code", Label: "Verification code", Secret: true}},
		}, nil)
		if err != nil || values["code"] != "1234" {
			t.Fatalf("monochrome=%t, submitted value missing: %v", monochrome, err)
		}
		output := out.String()
		if !strings.Contains(output, "╔") || !strings.Contains(output, "╟") || strings.Contains(output, "1234") {
			t.Fatalf("monochrome=%t, lost the distinct frame or disclosed the code", monochrome)
		}
	}
}

func formMouse(button, x, y int, pressed bool) string {
	final := "M"
	if !pressed {
		final = "m"
	}
	return fmt.Sprintf("\x1b[<%d;%d;%d%s", button, x, y, final)
}
func TestFormMouseFieldsButtonsAndCaret(t *testing.T) {
	for _, profile := range []Profile{{Cols: 40, Rows: 20}, {Cols: 80, Rows: 25}, {Cols: 132, Rows: 43}} {
		t.Run(fmt.Sprint(profile), func(t *testing.T) {
			view := newFormView(profile, 2)
			input := formMouse(0, view.left+view.valueX+2, view.top+3, true) + "!" +
				formMouse(0, view.left+view.valueX, view.top+4, true) +
				formMouse(0, view.left+view.buttons[0].X+1, view.top+view.buttons[0].Y, true)
			c, out := formConsole(input, profile.Cols, profile.Rows)
			v, err := c.Form(t.Context(), FormOptions{Title: "Dialog", Fields: []FormField{{ID: "name", Label: "Name", Value: "Alpha"}, {ID: "mode", Label: "Mode", Value: "false", Options: []string{"false", "true"}}}}, nil)
			if err != nil || v["name"] != "Al!pha" || v["mode"] != "true" {
				t.Fatalf("mouse edit: %v %v", v, err)
			}
			if !strings.Contains(out.String(), "┌") || !strings.Contains(out.String(), "┤") || !strings.Contains(out.String(), "└") {
				t.Fatal("dialog frame/buttons not drawn")
			}
			if !strings.HasSuffix(out.String(), "\x1b[?1006l\x1b[?1003l"+Reset+"\x1b[?25h") {
				t.Fatal("mouse tracking not restored")
			}
		})
	}
}
func TestFormMouseSaveValidatesAndCancelDiscards(t *testing.T) {
	view := newFormView(Profile{Cols: 80, Rows: 25}, 1)
	save := formMouse(0, view.left+view.buttons[0].X+5, view.top+view.buttons[0].Y+1, true)
	input := save + formMouse(0, view.left+2, view.top+3, true) + "Valid" + save
	c, out := formConsole(input, 80, 25)
	v, err := c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "name", Label: "Name", Required: true}}}, nil)
	if err != nil || v["name"] != "Valid" || !strings.Contains(out.String(), "a value is required") {
		t.Fatalf("click bypassed validation: %v %v", v, err)
	}
	c, _ = formConsole("discarded"+formMouse(0, view.left+view.buttons[1].X, view.top+view.buttons[1].Y+2, true), 80, 25)
	v, err = c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "name", Value: "before"}}}, nil)
	if !errors.Is(err, ErrCancelled) || v != nil {
		t.Fatalf("mouse Cancel saved draft: %v %v", v, err)
	}
}
func TestFormMouseIgnoresHoverReleaseAndOutsideClicks(t *testing.T) {
	view := newFormView(Profile{Cols: 80, Rows: 25}, 1)
	x, y := view.left+view.buttons[1].X+4, view.top+view.buttons[1].Y+1
	input := formMouse(35, x, y, true) + formMouse(0, x, y, false) + formMouse(2, x, y, true) + formMouse(0, 1, 1, true) + "\x13"
	c, _ := formConsole(input, 80, 25)
	v, err := c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "name", Value: "before"}}}, nil)
	if err != nil || v["name"] != "before" {
		t.Fatalf("non-click activated Cancel: %v %v", v, err)
	}
}
func TestFormMouseScrollHitTestingAndWideText(t *testing.T) {
	profile := Profile{Cols: 40, Rows: 20}
	view := newFormView(profile, 15)
	fields := make([]FormField, 15)
	for i := range fields {
		fields[i] = FormField{ID: fmt.Sprint(i), Label: fmt.Sprint(i), Value: "before"}
	}
	input := formMouse(65, view.left+3, view.top+4, true) + formMouse(65, view.left+3, view.top+4, true) + formMouse(0, view.left+2, view.top+3, true) + "changed\x13"
	c, _ := formConsole(input, 40, 20)
	values, err := c.Form(t.Context(), FormOptions{Fields: fields}, nil)
	if err != nil || values["1"] != "changed" || values["0"] != "before" {
		t.Fatalf("scroll/click mapped to wrong field: %v %v", values, err)
	}
	view = newFormView(Profile{Cols: 80, Rows: 25}, 1)
	c, _ = formConsole(formMouse(0, view.left+view.valueX+2, view.top+3, true)+"!\x13", 80, 25)
	values, err = c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "text", Value: "a世界b"}}}, nil)
	if err != nil || values["text"] != "a!世界b" {
		t.Fatalf("wide-rune caret: %v %v", values, err)
	}
}
func TestFormChoicePopupMouseAndKeyboard(t *testing.T) {
	profile := Profile{Cols: 80, Rows: 25}
	view := newFormView(profile, 1)
	fields := []FormField{{ID: "action", Label: "Action", Value: "action-00"}}
	for i := 0; i < 30; i++ {
		fields[0].Options = append(fields[0].Options, fmt.Sprintf("action-%02d", i))
	}
	open := formMouse(0, view.left+view.valueX+view.valueWidth, view.top+3, true)
	popup := view.popupBounds(0, 0, len(fields[0].Options))
	// Wheel advances the highlighted item to 9 and scrolls the list offset to 2.
	input := open + strings.Repeat(formMouse(65, view.left+popup.X+2, view.top+popup.Y+2, true), 3) + formMouse(0, view.left+popup.X+2, view.top+popup.Y+2, true) + "\x13"
	c, _ := formConsole(input, 80, 25)
	values, err := c.Form(t.Context(), FormOptions{Fields: fields}, nil)
	if err != nil || values["action"] != "action-03" {
		t.Fatalf("dropdown selection: %v %v", values, err)
	}
	c, _ = formConsole("\x1bOS\x1b[F\r\x13", 80, 25)
	values, err = c.Form(t.Context(), FormOptions{Fields: fields}, nil)
	if err != nil || values["action"] != "action-29" {
		t.Fatalf("keyboard dropdown: %v %v", values, err)
	}
	// The first click outside the popup dismisses it without clicking Save.
	save := formMouse(0, view.left+view.buttons[0].X+1, view.top+view.buttons[0].Y+1, true)
	c, _ = formConsole(open+save+"\x15action-02\x13", 80, 25)
	values, err = c.Form(t.Context(), FormOptions{Fields: fields}, nil)
	if err != nil || values["action"] != "action-02" {
		t.Fatalf("popup clicked through to Save: %v %v", values, err)
	}
}

func TestFormMouseCaretUsesDisplayedWindowAndMasksSecrets(t *testing.T) {
	profile := Profile{Cols: 80, Rows: 25}
	view := newFormView(profile, 2)
	long := "start-" + strings.Repeat("x", 90) + "-end"
	input := formMouse(0, view.left+view.valueX+1, view.top+4, true) + "!\x13"
	c, _ := formConsole(input, 80, 25)
	values, err := c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "first", Value: "first"}, {ID: "long", Value: long}}}, nil)
	if err != nil || values["long"] != "s!"+long[1:] {
		t.Fatalf("click used hidden end of inactive field: %v %v", values, err)
	}
	view = newFormView(profile, 1)
	c, out := formConsole(formMouse(0, view.left+view.valueX+1, view.top+3, true)+"!\x13", 80, 25)
	values, err = c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "secret", Value: "界abc", Secret: true}}}, nil)
	if err != nil || values["secret"] != "界!abc" || strings.Contains(out.String(), "界") {
		t.Fatalf("secret caret leaked/measured real glyph: %v %v", values, err)
	}
}
func TestFormDialogDrawingStaysWithinScreenAndMatchesMouseTargets(t *testing.T) {
	for _, profile := range []Profile{{Cols: 40, Rows: 20}, {Cols: 80, Rows: 25}, {Cols: 132, Rows: 43}, {Cols: 240, Rows: 100}} {
		fields := make([]FormField, 14)
		values := FormValues{}
		for i := range fields {
			fields[i] = FormField{ID: fmt.Sprint(i), Label: "Field", Value: "Value"}
			values[fields[i].ID] = "Value"
		}
		fields[0].Options = []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}
		view := newFormView(profile, len(fields))
		for _, popup := range []*formChoicePopup{nil, {selected: 8}} {
			rendered := view.render(FormOptions{Title: "Real dialog", Fields: fields}, values, 0, -1, 0, 3, false, "", popup)
			rendered = strings.ReplaceAll(strings.ReplaceAll(rendered, "\x1b[?25l", ""), "\x1b[?25h", "")
			screen, err := rasterizeANSI(rendered, profile.Cols, profile.Rows)
			if err != nil {
				t.Fatalf("%+v drawing crossed screen bounds: %v", profile, err)
			}
			for i, button := range view.buttons {
				x, y := view.left+button.X, view.top+button.Y
				if view.hit(x, y, 0, len(fields)) != len(fields)+i {
					t.Fatal("button not clickable across its border")
				}
				if popup == nil && screen.cells[(y-1)*profile.Cols+x-1].text != "┌" {
					t.Fatal("button drawing does not match hit rectangle")
				}
			}
		}
	}
}

func TestFormChoicePopupTypeAheadAndEscape(t *testing.T) {
	options := []string{"account", "back", "mail", "mail_command", "self_validate"}
	c, _ := formConsole("\x1bOSmail_command\r\x13", 80, 25)
	values, err := c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "action", Value: "back", Options: options}}}, nil)
	if err != nil || values["action"] != "mail_command" {
		t.Fatalf("dropdown search: %v %v", values, err)
	}
	c, _ = formConsole("\x1bOS\x1b[F\x1b\x13", 80, 25)
	values, err = c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "action", Value: "back", Options: options}}}, nil)
	if err != nil || values["action"] != "back" {
		t.Fatalf("Escape committed/cancelled entire form: %v %v", values, err)
	}
}

func TestFormButtonKeyboardFocus(t *testing.T) {
	c, _ := formConsole("\x1b[Z\x1b[D\r", 80, 25)
	values, err := c.Form(t.Context(), FormOptions{Fields: []FormField{{ID: "name", Value: "retained"}}}, nil)
	if err != nil || values["name"] != "retained" {
		t.Fatalf("Left from Cancel did not select Save: %v %v", values, err)
	}
}
