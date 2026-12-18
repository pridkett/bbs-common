package doorctx

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCompanionTask(t *testing.T) {
	for _, op := range []string{"pickup", "walk"} {
		task := CompanionTask{Operation: op, Handle: "ABCDEFGH_123456789-"}
		data, err := json.Marshal(CompanionRequest{Op: "task", Task: &task})
		var req CompanionRequest
		if err != nil || json.Unmarshal(data, &req) != nil || req.Task == nil || *req.Task != task || !req.Task.Valid() {
			t.Fatal("task round trip")
		}
	}
	for _, bad := range []CompanionTask{{"trade", "0123456789abcdef"}, {"walk", "raw-id"}, {"walk", "0123456789abcdef\r"}, {"pickup", strings.Repeat("x", 65)}} {
		if bad.Valid() {
			t.Fatal("accepted invalid proposal")
		}
	}
	b, _ := json.Marshal(CompanionResponse{Status: "answered", Answer: "walk"})
	if strings.Contains(string(b), "task") {
		t.Fatal("tip carried task")
	}
}
