package sessions

import "encoding/json"

// The names a rollout gives its lines, as far as they change what vulture
// carries from one line to the next.
const (
	sessionMeta      = "session_meta"
	turnContext      = "turn_context"
	compactedLine    = "compacted"
	contextCompacted = "context_compacted"
	itemCompleted    = "item_completed"
	usageRecord      = "token_usage_record"
	tokenCount       = "token_count"
	reasoning        = "reasoning"
	userMessage      = "user_message"
	agentMessage     = "agent_message"
	shellCall        = "local_shell_call"
	responseItem     = "response_item"
	eventMessage     = "event_msg"
)

// rolloutCalls and rolloutOutputs are the response items that call a tool
// and give its result.
var (
	rolloutCalls = map[string]bool{"function_call": true,
		"custom_tool_call": true, shellCall: true}
	rolloutOutputs = map[string]bool{"function_call_output": true,
		"custom_tool_call_output": true}
)

// rolled is what karl needs of one line of a rollout.
type rolled struct {
	// line is its type, and payload the fields of what it carries.
	line    string
	payload rolledPayload
}

// rolledPayload is the fields of a payload that are followed.
type rolledPayload struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	CallID string `json:"call_id"`
	Item   struct {
		Type   string `json:"type"`
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"item"`
}

// readRolled reads a line, and reports whether vulture would take it for a
// record at all.
func readRolled(line []byte) (rolled, bool) {
	var read struct {
		Timestamp string          `json:"timestamp"`
		Type      string          `json:"type"`
		Payload   json.RawMessage `json:"payload"`
	}
	if json.Unmarshal(line, &read) != nil {
		return rolled{}, false
	}
	found := rolled{line: read.Type}
	// A field of the wrong type leaves the others read, as in vulture.
	_ = json.Unmarshal(read.Payload, &found.payload)
	return found, true
}

// read reports whether vulture makes anything of the line beyond a record.
func (of rolled) read() bool {
	kind := of.payload.Type
	switch of.line {
	// A rule with no subtype takes a payload with no type only.
	case compactedLine, usageRecord:
		return kind == ""
	case eventMessage:
		return kind == userMessage || kind == agentMessage ||
			kind == itemCompleted || kind == contextCompacted ||
			kind == tokenCount
	case responseItem:
		return kind == reasoning || rolloutCalls[kind] ||
			rolloutOutputs[kind]
	}
	return false
}

// callID is the id of the call a line makes, or nothing.
func (of rolled) callID() string {
	switch {
	case of.line != responseItem || !rolloutCalls[of.payload.Type]:
		return ""
	case of.payload.Type == shellCall && of.payload.CallID == "":
		return of.payload.ID
	}
	return of.payload.CallID
}

// answered is the id of the call whose result a line gives, or nothing.
func (of rolled) answered() string {
	if of.line != responseItem || !rolloutOutputs[of.payload.Type] {
		return ""
	}
	return of.payload.CallID
}
