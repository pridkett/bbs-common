package doorctx

// CompanionLink authorizes one native terminal to use the board's private
// question bridge. The socket and token expire with the launch. A worker
// serving multiple callers must keep the link on the individual session.
// It grants no access to MCP tools.
type CompanionLink struct {
	Socket string `json:"socket"`
	Token  string `json:"token"`
}

// Suppress sensitive fields in ordinary diagnostic formatting.
func (CompanionLink) String() string   { return "[private companion link]" }
func (CompanionLink) GoString() string { return "[private companion link]" }

// CompanionTask is one approved operation on a visible, opaque handle.
// The terminal retains the target and all authority. A reply can echo
// this exact proposal or decline it, never substitute a different task.
type CompanionTask struct {
	Operation string `json:"operation"`
	Handle    string `json:"handle"`
}

func (t CompanionTask) Valid() bool {
	if (t.Operation != "pickup" && t.Operation != "walk") || len(t.Handle) < 16 || len(t.Handle) > 64 {
		return false
	}
	for _, r := range t.Handle {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// CompanionRequest is one JSON request on the launch's Unix socket. The
// host derives board, account, terminal and game from the launch. The game
// supplies a local character reference and only explicitly shared details.
// Operations are list, invite, ask, task, poll, cancel and leave.
type CompanionRequest struct {
	Task       *CompanionTask  `json:"task,omitempty"`
	Version    int             `json:"version"`
	Token      string          `json:"token"`
	Op         string          `json:"op"`
	Character  string          `json:"character,omitempty"`
	InstanceID string          `json:"instance_id,omitempty"`
	Invite     string          `json:"invite,omitempty"`
	QuestionID string          `json:"question_id,omitempty"`
	Text       string          `json:"text,omitempty"`
	Context    *CompanionScene `json:"context,omitempty"`
}

// CompanionScene deliberately excludes raw terminal data and chat.
type CompanionScene struct {
	Panel   string            `json:"panel,omitempty"`
	Objects []CompanionObject `json:"objects,omitempty"`
}

type CompanionObject struct {
	Name   string `json:"name"`
	Action string `json:"action,omitempty"`
	East   int    `json:"east,omitempty"`
	South  int    `json:"south,omitempty"`
}

// CompanionInfo identifies a helper available to this player and game.
type CompanionInfo struct {
	InstanceID string `json:"instance_id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
}

// CompanionResponse contains only this launch's view. An error response
// has a nonempty Error code and contains no question or answer text.
type CompanionResponse struct {
	Task       *CompanionTask  `json:"task,omitempty"`
	Version    int             `json:"version"`
	Error      string          `json:"error,omitempty"`
	Helpers    []CompanionInfo `json:"helpers,omitempty"`
	Invite     string          `json:"invite,omitempty"`
	QuestionID string          `json:"question_id,omitempty"`
	Status     string          `json:"status,omitempty"`
	Answer     string          `json:"answer,omitempty"`
	TTLSeconds int             `json:"ttl_seconds,omitempty"`
}
