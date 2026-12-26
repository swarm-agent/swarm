package standin

import (
	"encoding/json"
	"fmt"
)

// ClaudeModel is one of Claude Code's own list: what it is chosen by, and what that stands for.
type ClaudeModel struct{ Value, Name, Stands string }

// ClaudeLists are how versions of Claude Code list the same newest model.
var ClaudeLists = map[string][]ClaudeModel{
	"short": {{"default", "Default", "claude-opus-5-6[1m]"}, {"opus", "Opus 5.6", "claude-opus-5-6-20261201[1m]"}, {"haiku", "Haiku 5.5", "claude-haiku-5-5"}},
	"full":  {{"default", "Default", "claude-opus-5-6"}, {"claude-opus-5-6", "Opus 5.6", ""}, {"haiku", "Haiku 5.5", "claude-haiku-5-5"}},
	"older": {{"default", "Default", "claude-opus-5-5"}, {"opus", "Opus 5.5", "claude-opus-5-5"}, {"haiku", "Haiku 5.5", "claude-haiku-5-5"}},
}

// ClaudeHello is the line with which Claude Code answers Swarm's first one.
func ClaudeHello(list []ClaudeModel) string {
	models := []map[string]any{}
	for _, m := range list {
		models = append(models, map[string]any{"value": m.Value, "displayName": m.Name, "resolvedModel": m.Stands, "supportedEffortLevels": []string{"low", "medium", "high"}})
	}
	b, _ := json.Marshal(models)
	return fmt.Sprintf(`{"type":"control_response","response":{"subtype":"success","request_id":"hello","response":{"models":%s}}}`+"\n", b)
}
