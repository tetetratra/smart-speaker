package brain

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func measureOrigin(req types.BrainRequest) (id, source string) {
	if req.Silence != nil {
		return req.Silence.Reply.ID, ""
	}
	if req.Input == nil {
		return "", ""
	}
	switch req.Input.Source {
	case types.TextInputSource:
		source = "text"
	case types.RealtimeSource:
		source = "voice"
	case "remind":
		source = "reminder"
	}
	return req.Input.ID, source
}

func (s *stage) measureRequest(req types.BrainRequest, step int, model ModelSettings) aiusage.Call {
	if s.cfg.Usage == nil || req.RequestID == "" {
		return aiusage.Call{}
	}
	origin, source := measureOrigin(req)
	purpose, class, group := "answer", aiusage.Mixed, ""
	switch {
	case step > 0:
		purpose, class = "tool_step", aiusage.Tool
	case req.Silence != nil:
		purpose = "silence"
	case source == "reminder":
		purpose = "reminder"
	case req.Input != nil && req.Input.Role == types.RoleBackground && source == "":
		purpose = "background"
	}
	if source == "" && req.ReplyTo() != "" {
		group = "outside"
	}
	return aiusage.Call{ID: fmt.Sprintf("%s/%d", req.RequestID, step), Origin: origin, Group: group, AI: aiusage.Brain, Model: model.Model, ReasoningEffort: model.ReasoningEffort, Purpose: purpose, Class: class, Status: "pending", Standard: aiusage.StandardEndpoint(s.cfg.Endpoint)}
}

func finishMeasurement(c *aiusage.Call, out output, state string) {
	if c.Class != aiusage.Tool && len(out.calls) == 0 && !c.WebSearch && c.Purpose != "background" {
		c.Class = aiusage.Ordinary
	}
	switch state {
	case "failed", "incomplete", "cancelled":
		c.Status = state
		return
	}
	if len(out.calls) > 0 {
		c.Status = "tool_call"
		return
	}
	for _, raw := range out.items {
		var m struct{ Content []struct{ Type string } }
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		for _, p := range m.Content {
			if p.Type == "refusal" {
				c.Status = "refusal"
				return
			}
		}
	}
	var parsed struct {
		NoReply bool `json:"no_reply"`
		Text    string
	}
	if json.Unmarshal([]byte(out.text), &parsed) != nil || !parsed.NoReply && strings.TrimSpace(parsed.Text) == "" {
		c.Status = "invalid"
	} else if parsed.NoReply {
		c.Status = "no_reply"
	} else {
		c.Status = "completed"
	}
}

func usageNumber(v *int64) any {
	if v == nil {
		return "不明"
	}
	return *v
}
