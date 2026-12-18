package terminal

// Keep submitted shortcuts on the caller's console, including typos that
// the caller may want to recall and correct. Never record ordinary fields.
func (c *Console) rememberCommand(command string) {
	const limit = 32
	if !c.submitted(command) || command == c.SubmitPrefix {
		return
	}
	n := len(c.history)
	if n > 0 && c.history[n-1] == command {
		return
	}
	if n == limit {
		copy(c.history, c.history[1:])
		c.history = c.history[:n-1]
	}
	c.history = append(c.history, command)
}

// A cursor belongs to one prompt. Offset zero is the caller's draft.
type historyCursor struct {
	offset int
	draft  string
}

func (c *Console) recallCommand(h *historyCursor, command, seq string) (string, bool) {
	if !c.submitted(command) {
		return "", false
	}
	switch seq {
	case "[A", "OA":
		if h.offset == 0 {
			h.draft = command
		}
		if h.offset < len(c.history) {
			h.offset++
		}
	case "[B", "OB":
		if h.offset == 0 {
			return command, true
		}
		h.offset--
	default:
		return "", false
	}
	if h.offset == 0 {
		return h.draft, true
	}
	return c.history[len(c.history)-h.offset], true
}
