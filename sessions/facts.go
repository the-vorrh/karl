package sessions

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"time"
)

// The kinds of thing a line can be found by.
const (
	byUUID  = "uuid"
	byCall  = "call"
	byStamp = "time"
)

// facts is what a read that goes on needs of one Claude Code line: what it
// can be found by, and what it looks up in earlier lines.
type facts struct {
	// uuid and stamp name the line. Only a user or assistant line with a
	// readable time has a stamp, since only those have copies.
	uuid, stamp string
	// calls are the tools it calls, and answers those it gives results of.
	calls, answers []string
	// preserved are the messages a compaction here keeps.
	preserved []string
	// turn and boundary say which way the line leaves a compaction.
	turn, boundary bool
	// versioned says it names the harness's version.
	versioned bool
}

// spoken is the fields of a line that facts come from.
type spoken struct {
	Type      string          `json:"type"`
	Subtype   string          `json:"subtype"`
	UUID      string          `json:"uuid"`
	Timestamp string          `json:"timestamp"`
	Version   string          `json:"version"`
	Message   json.RawMessage `json:"message"`
	Compact   struct {
		Preserved struct {
			UUIDs []string `json:"uuids"`
		} `json:"preservedMessages"`
	} `json:"compactMetadata"`
}

// readFacts reads a line, and reports whether vulture would take it for a
// record at all. A field of the wrong type is passed over, as vulture does.
func readFacts(line []byte) (facts, bool) {
	var read spoken
	var mistyped *json.UnmarshalTypeError
	err := json.Unmarshal(line, &read)
	if err != nil && !errors.As(err, &mistyped) || !object(line) ||
		len(read.Message) > 0 && !object(read.Message) &&
			string(read.Message) != "null" {
		return facts{}, false
	}
	found := facts{uuid: read.UUID, versioned: read.Version != "",
		turn: read.Subtype == "" &&
			(read.Type == "user" || read.Type == "assistant"),
		boundary: read.Type == "system" &&
			read.Subtype == "compact_boundary"}
	if found.boundary {
		found.preserved = read.Compact.Preserved.UUIDs
	}
	if _, err := time.Parse(time.RFC3339Nano, read.Timestamp); err == nil &&
		found.turn {
		found.stamp = read.Timestamp
	}
	found.tools(read.Message)
	return found, true
}

// object reports whether a text of JSON is an object.
func object(text []byte) bool {
	trimmed := bytes.TrimSpace(text)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

// tools reads which tools a message calls and answers. Most messages do
// neither, and are not parsed again.
func (found *facts) tools(message []byte) {
	if !bytes.Contains(message, []byte("tool_")) &&
		!bytes.Contains(message, []byte(`\u`)) {
		return
	}
	var said struct {
		Content []struct {
			Type      string `json:"type"`
			ID        string `json:"id"`
			ToolUseID string `json:"tool_use_id"`
		} `json:"content"`
	}
	// Content that is words and not blocks calls nothing, and a block of
	// the wrong shape leaves the others read.
	_ = json.Unmarshal(message, &said)
	for _, block := range said.Content {
		switch block.Type {
		case "tool_use":
			found.calls = append(found.calls, block.ID)
		case "tool_result":
			found.answers = append(found.answers, block.ToolUseID)
		}
	}
}

// refs are what the line can be found by.
func (found facts) refs() []int64 {
	var made []int64
	if found.uuid != "" {
		made = append(made, ref(byUUID, found.uuid))
	}
	if found.stamp != "" {
		made = append(made, ref(byStamp, found.stamp))
	}
	for _, call := range found.calls {
		made = append(made, ref(byCall, call))
	}
	return made
}

// ref is the hash a line is indexed under. Two things with one hash only
// mean a line more is read than was needed.
func ref(kind, value string) int64 {
	sum := sha256.Sum256([]byte(kind + "\x00" + value))
	// #nosec G115 -- a hash's bits, and either sign serves
	return int64(binary.BigEndian.Uint64(sum[:8]))
}
