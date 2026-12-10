package terminal

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

type composerHit struct {
	row, col, width int
	command         string
}
type composerButton struct {
	label, command string
	primary        bool
}

type messageEditor struct {
	console                                           *Console
	options                                           TextEditorOptions
	alerts                                            <-chan Notification
	subject, body                                     *textBuffer
	focus                                             int // Subject, message, then visible action buttons.
	mode                                              string
	menuFocus                                         int
	top, previewTop                                   int
	layout                                            textLayout
	geometry                                          composerGeometry
	hits                                              []composerHit
	lastRows                                          map[int]string
	overwrite, followCaret, dirty, saveFailed, failed bool
	notice, status                                    string
	saved                                             EditorDocument
	timer                                             *time.Timer
	clipboard, lastSelection                          string
	clipboardPending                                  bool
}

// EditMessage is a terminal-native message form: subject, body, audience,
// preview and actions share one screen. All input and checkpoints run on the
// session owner; no background goroutine races a draft revision or terminal.
func (c *Console) EditMessage(ctx context.Context, document EditorDocument, maxBytes int, options TextEditorOptions, alerts <-chan Notification) (result EditorDocument, action EditorAction, err error) {
	c.refreshProfile()
	result = document
	if _, err = NewProfile(c.Profile.Cols, c.Profile.Rows); err != nil {
		return
	}
	if maxBytes < 1 || maxBytes > 16384 || len(document.Body) > maxBytes || !utf8.ValidString(document.Body) || !utf8.ValidString(document.Subject) || utf8.RuneCountInString(document.Subject) > 80 || Plain(document.Subject) != document.Subject {
		err = fmt.Errorf("invalid editor document or limit")
		return
	}
	for _, line := range strings.Split(document.Body, "\n") {
		if Plain(line) != line {
			err = fmt.Errorf("editor needs plain message text")
			return
		}
	}
	e := &messageEditor{console: c, options: options, alerts: alerts, subject: newTextBuffer(document.Subject, 320), body: newTextBuffer(document.Body, maxBytes), focus: 1, mode: "edit", followCaret: true, lastRows: map[int]string{}, saved: document}
	if document.Subject == "" && !options.ReadOnlySubject {
		e.focus = 0
	}
	if options.Title == "" {
		e.options.Title = "New message"
	}
	if options.ActionLabel == "" {
		e.options.ActionLabel = "Post message"
	}
	if options.Audience == "" {
		e.options.Audience = "Public message"
	}
	e.status = "Changes stay in this call"
	if options.Checkpoint != nil {
		e.status = "Draft saved"
	}
	defer func() {
		result = e.document()
		if e.timer != nil {
			e.timer.Stop()
		}
		if !e.failed {
			err = errors.Join(err, e.write(Reset+"\x1b[?7h\x1b[?25h\x1b[?1006l\x1b[?1002l\x1b[?2004l\x1b]777;RGEDITOR;closed\x07"+Clear))
		}
	}()
	if err = e.write(Reset + Clear + "\x1b[r\x1b[?7l\x1b[?1002h\x1b[?1006h\x1b[?2004h\x1b]777;RGEDITOR;open\x07"); err != nil {
		return
	}
	for {
		if err = e.render(); err != nil {
			return
		}
		var key composerKey
		key, err = e.readKey(ctx)
		if err != nil {
			return
		}
		var done bool
		action, done = e.handle(ctx, key)
		if done {
			return
		}
	}
}

func (e *messageEditor) reflow() (bool, error) {
	if !e.console.refreshProfile() {
		return false, nil
	}
	clear(e.lastRows)
	e.followCaret = true
	if err := e.write(Clear); err != nil {
		return true, err
	}
	return true, e.render()
}

func (e *messageEditor) document() EditorDocument {
	return EditorDocument{string(e.subject.text), string(e.body.text)}
}
func (e *messageEditor) write(s string) error {
	if err := e.console.Write(s); err != nil {
		e.failed = true
		return fmt.Errorf("%w: %w", ErrOutput, err)
	}
	return nil
}
func validEditorSubject(subject string) bool {
	return strings.TrimSpace(subject) != "" && utf8.RuneCountInString(subject) <= 80 && Plain(subject) == subject
}

func (e *messageEditor) changed() {
	e.followCaret = true
	e.dirty = e.document() != e.saved
	e.notice = ""
	if !e.dirty {
		e.status = "Changes stay in this call"
		if e.options.Checkpoint != nil {
			e.status = "Draft saved"
		}
		if e.timer != nil {
			e.timer.Stop()
		}
		return
	}
	if e.options.Checkpoint == nil {
		e.status = "Unsaved changes"
		return
	}
	e.status = "Unsaved changes"
	delay := e.options.AutosaveDelay
	if delay <= 0 {
		delay = 700 * time.Millisecond
	}
	if e.timer == nil {
		e.timer = time.NewTimer(delay)
	} else {
		if !e.timer.Stop() {
			select {
			case <-e.timer.C:
			default:
			}
		}
		e.timer.Reset(delay)
	}
}

func (e *messageEditor) saveDraft(ctx context.Context) bool {
	if e.options.Checkpoint == nil {
		e.notice = "This composition has no saved draft. Finish it or keep writing."
		return false
	}
	if e.timer != nil {
		e.timer.Stop()
	}
	if err := e.options.Checkpoint(ctx, e.document()); err != nil {
		e.status = "Draft not saved"
		e.saveFailed = true
		e.notice = "Could not save. Your text is still here; Ctrl+S retries."
		return false
	}
	e.saved = e.document()
	e.dirty = false
	e.saveFailed = false
	e.status = "Draft saved"
	e.notice = ""
	return true
}

func (e *messageEditor) buttons() []composerButton {
	if e.mode == "preview" {
		return []composerButton{{"Back to writing", "edit", false}, {e.options.ActionLabel, "publish", true}}
	}
	buttons := []composerButton{{e.options.ActionLabel, "publish", true}}
	if e.options.AllowLater {
		buttons = append(buttons, composerButton{"Save draft", "draft", false})
	}
	return append(buttons, composerButton{"Preview", "preview", false}, composerButton{"More ...", "menu", false})
}

func (e *messageEditor) publish() (EditorAction, bool) {
	if !validEditorSubject(string(e.subject.text)) {
		e.focus = 0
		e.mode = "edit"
		e.notice = "Give your message a subject first."
		return EditorLine, false
	}
	if strings.TrimSpace(string(e.body.text)) == "" {
		e.focus = 1
		e.mode = "edit"
		e.notice = "Write a message before posting."
		return EditorLine, false
	}
	return EditorSave, true
}

func (e *messageEditor) activate(ctx context.Context, command string) (EditorAction, bool) {
	switch command {
	case "publish":
		return e.publish()
	case "draft":
		if e.saveDraft(ctx) {
			e.notice = "Draft saved. Keep writing, or Esc to close."
		}
	case "keep":
		if e.options.AllowLater {
			if e.options.Checkpoint == nil || e.saveDraft(ctx) {
				return EditorLater, true
			}
		}
	case "line":
		return EditorLine, true
	case "discard":
		e.mode = "discard"
		e.menuFocus = 0
	case "confirm-discard":
		return EditorDiscard, true
	case "help":
		e.mode = "help"
		e.menuFocus = 0
	case "preview":
		e.mode = "preview"
		e.previewTop = 0
		e.focus = 2
		e.body.lastType = time.Time{}
	case "edit":
		e.mode = "edit"
		e.focus = 1
		e.followCaret = true
	case "close":
		if strings.TrimSpace(string(e.subject.text)) == "" && strings.TrimSpace(string(e.body.text)) == "" {
			return EditorDiscard, true
		}
		fallthrough
	case "menu":
		e.mode = "menu"
		e.menuFocus = 0
		e.body.lastType = time.Time{}
	}
	return EditorLine, false
}

func (e *messageEditor) handle(ctx context.Context, key composerKey) (EditorAction, bool) {
	if key.key == "mouse" {
		return e.mouse(ctx, key.mouse)
	}
	if key.key == "" {
		return EditorLine, false
	}
	if key.key == "save-draft" && e.options.Checkpoint != nil {
		return e.activate(ctx, "draft")
	}
	if e.mode == "discard" {
		if key.key == "text" && strings.EqualFold(key.text, "y") {
			return EditorDiscard, true
		}
		if key.key == "escape" || key.key == "text" && strings.EqualFold(key.text, "n") {
			e.mode = "edit"
			return EditorLine, false
		}
		if key.key == "tab" || key.key == "[C" || key.key == "[D" {
			e.menuFocus = 1 - e.menuFocus
		}
		if key.key == "enter" && e.menuFocus == 1 {
			return EditorDiscard, true
		}
		if key.key == "enter" {
			e.mode = "edit"
		}
		return EditorLine, false
	}
	if e.mode == "help" {
		if key.key == "escape" || key.key == "enter" || key.key == "OP" {
			e.mode = "edit"
		}
		return EditorLine, false
	}
	if e.mode == "menu" {
		if key.key == "escape" {
			e.mode = "edit"
			return EditorLine, false
		}
		commands := e.menuCommands()
		switch key.key {
		case "[A", "OA", "[Z":
			e.menuFocus = (e.menuFocus + len(commands) - 1) % len(commands)
		case "[B", "OB", "tab":
			e.menuFocus = (e.menuFocus + 1) % len(commands)
		case "enter":
			return e.activate(ctx, commands[e.menuFocus].command)
		case "text":
			switch strings.ToLower(key.text) {
			case "s":
				return e.publish() // Existing Esc,S still finishes a message.
			case "c":
				return e.activate(ctx, "edit")
			case "k":
				return e.activate(ctx, "keep")
			case "l":
				return e.activate(ctx, "line")
			case "d":
				return e.activate(ctx, "discard")
			case "h", "?":
				return e.activate(ctx, "help")
			}
		}
		return EditorLine, false
	}
	switch key.key {
	case "[13;5u", "OQ", "[12~":
		return e.publish()
	case "save-draft":
		if e.options.AllowLater {
			if e.options.Checkpoint != nil {
				return e.activate(ctx, "draft")
			}
			return EditorLater, true
		}
		return e.publish()
	case "OP", "[11~":
		return e.activate(ctx, "help")
	case "OR", "[13~":
		return e.activate(ctx, "draft")
	case "OS", "[14~":
		if e.mode == "preview" {
			return e.activate(ctx, "edit")
		}
		return e.activate(ctx, "preview")
	case "escape":
		if e.mode == "preview" {
			return e.activate(ctx, "edit")
		}
		return e.activate(ctx, "close")
	}
	if e.mode == "preview" {
		switch key.key {
		case "[A", "OA":
			e.previewTop = max(0, e.previewTop-1)
		case "[B", "OB":
			e.previewTop++
		case "[5~":
			e.previewTop = max(0, e.previewTop-e.geometry.height)
		case "[6~":
			e.previewTop += e.geometry.height
		case "tab", "[Z", "[C", "[D":
			e.focus = 2 + (e.focus-1)%len(e.buttons())
		case "enter":
			return e.activate(ctx, e.buttons()[max(0, e.focus-2)%len(e.buttons())].command)
		}
		return EditorLine, false
	}
	if key.key == "tab" || key.key == "[Z" || key.key == "[17~" {
		count := 2 + len(e.buttons())
		delta := 1
		if key.key == "[Z" {
			delta = -1
		}
		e.focus = (e.focus + delta + count) % count
		if e.options.ReadOnlySubject && e.focus == 0 {
			e.focus = (e.focus + delta + count) % count
		}
		e.body.lastType = time.Time{}
		e.subject.lastType = time.Time{}
		return EditorLine, false
	}
	if e.focus >= 2 {
		switch key.key {
		case "enter":
			return e.activate(ctx, e.buttons()[e.focus-2].command)
		case "[D", "OD":
			e.focus = 2 + (e.focus-3+len(e.buttons()))%len(e.buttons())
		case "[C", "OC":
			e.focus = 2 + (e.focus-1)%len(e.buttons())
		}
		return EditorLine, false
	}
	b := e.body
	if e.focus == 0 {
		b = e.subject
	}
	before := e.document()
	startPosition := b.position
	selecting := false
	switch key.key {
	case "text":
		if e.focus == 0 && utf8.RuneCountInString(string(b.text))-selectionRunes(b)+1 > 80 {
			e.notice = "Keep the subject to 80 characters."
			break
		}
		b.coalesce = true
		if !b.typeText(key.text, e.overwrite) {
			e.notice = "Message limit reached. Shorten your text to continue."
		}
		b.coalesce = false
	case "paste":
		text := key.text
		if e.focus == 0 {
			text = strings.ReplaceAll(text, "\n", " ")
			if utf8.RuneCountInString(string(b.text))-selectionRunes(b)+utf8.RuneCountInString(text) > 80 {
				e.notice = "That paste exceeds the 80-character subject limit."
				break
			}
		}
		if !b.insert(text) {
			e.notice = "That paste exceeds the message limit. Nothing was inserted."
		}
	case "copy", "cut":
		start, end := b.selection()
		if start != end {
			e.clipboard = string(b.text[start:end])
			e.clipboardPending = true
			e.notice = "Selection copied."
			if key.key == "cut" {
				b.erase(start, end)
			}
		}
	case "paste-local":
		if e.clipboard != "" {
			if e.focus == 0 && (strings.Contains(e.clipboard, "\n") || utf8.RuneCountInString(string(b.text))-selectionRunes(b)+utf8.RuneCountInString(e.clipboard) > 80) {
				e.notice = "That selection is too long for the subject."
				break
			}
			if !b.insert(e.clipboard) {
				e.notice = "That selection exceeds the message limit."
			}
		}
	case "enter":
		if e.focus == 0 {
			e.focus = 1
		} else if !b.insert("\n") {
			e.notice = "Message limit reached."
		}
	case "backspace":
		b.remove(true)
	case "[3~":
		b.remove(false)
	case "undo":
		b.undo()
	case "redo", "[90;6u":
		b.redo()
	case "select-all":
		b.anchor = 0
		b.position = len(b.text)
		b.lastType = time.Time{}
	case "delete-line":
		b.deleteLine()
	case "delete-word":
		b.deleteWord()
	case "delete-previous-word", "[127;5u":
		start, end := b.selection()
		if start != end {
			b.erase(start, end)
		} else {
			b.word(-1, false)
			begin := b.position
			b.position = start
			b.erase(begin, start)
		}
	case "delete-to-end":
		end := b.position
		for end < len(b.text) && b.text[end] != '\n' {
			end++
		}
		b.erase(b.position, end)
	case "[2~":
		e.overwrite = !e.overwrite
	case "[1;2D", "[1;2C", "[1;2A", "[1;2B", "[1;2H", "[1;2F", "[1;6D", "[1;6C":
		selecting = true
		if b.anchor < 0 {
			b.anchor = b.position
		}
		fallthrough
	case "[A", "OA", "[B", "OB", "[C", "OC", "[D", "OD", "[H", "OH", "[1~", "[7~", "[F", "OF", "[4~", "[8~", "[1;5D", "[1;5C", "[5~", "[6~", "end":
		if !selecting {
			b.anchor = -1
		}
		b.lastType = time.Time{}
		code := key.key
		switch code {
		case "[D", "OD", "[1;2D":
			b.position = max(0, b.position-1)
			b.goal = -1
		case "[C", "OC", "[1;2C":
			b.position = min(len(b.text), b.position+1)
			b.goal = -1
		case "[1;5D", "[1;6D":
			b.word(-1, selecting)
		case "[1;5C", "[1;6C":
			b.word(1, selecting)
		case "[H", "OH", "[1~", "[7~", "[1;2H":
			b.edge(false)
		case "[F", "OF", "[4~", "[8~", "[1;2F", "end":
			b.edge(true)
		default:
			if e.focus == 1 {
				delta := 1
				if code == "[A" || code == "OA" || code == "[1;2A" {
					delta = -1
				}
				if code == "[5~" {
					delta = -e.geometry.height
				}
				if code == "[6~" {
					delta = e.geometry.height
				}
				b.vertical(e.layout, delta)
			}
		}
	}
	if before != e.document() {
		e.changed()
	} else if startPosition != b.position {
		e.followCaret = true
	}
	return EditorLine, false
}

func selectionRunes(b *textBuffer) int { start, end := b.selection(); return end - start }

func (e *messageEditor) mouse(ctx context.Context, event MouseEvent) (EditorAction, bool) {
	if event.Button&64 != 0 {
		delta := 3
		if event.Button&1 == 0 {
			delta = -3
		}
		if e.mode == "preview" {
			e.previewTop = max(0, e.previewTop+delta)
		} else {
			e.top = max(0, e.top+delta)
			e.followCaret = false
		}
		return EditorLine, false
	}
	if !event.Pressed || event.Button&3 != 0 {
		return EditorLine, false
	}
	if !event.Motion {
		for _, hit := range e.hits {
			if event.Row == hit.row && event.Column >= hit.col && event.Column < hit.col+hit.width {
				return e.activate(ctx, hit.command)
			}
		}
	}
	if e.mode != "edit" {
		return EditorLine, false
	}
	g := e.geometry
	if event.Row == g.subjectRow && !e.options.ReadOnlySubject {
		e.focus = 0
		e.subject.move(nearestTextPoint(e.subject.layout(1000), 0, max(0, event.Column-g.left-10)+g.subjectOffset), event.Motion || event.Button&4 != 0)
	} else if event.Row >= g.bodyRow && event.Row < g.bodyRow+g.height {
		e.focus = 1
		e.body.move(nearestTextPoint(e.layout, e.top+event.Row-g.bodyRow, max(0, event.Column-g.left-2)), event.Motion || event.Button&4 != 0)
	}
	e.followCaret = true
	return EditorLine, false
}

func nearestTextPoint(layout textLayout, row, col int) int {
	best, distance := -1, int(^uint(0)>>1)
	for i, p := range layout.points {
		if p.row == row {
			d := abs(p.col - col)
			if d < distance {
				best, distance = i, d
			}
		}
	}
	if best < 0 {
		return len(layout.points) - 1
	}
	return best
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
