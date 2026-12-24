// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package trial_test

// Made sources of the harnesses that are not Claude Code, and of single
// very large items.

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// line writes a value as one line of JSON.
func line(out *sink, value any) {
	text, err := json.Marshal(value, json.Deterministic(true))
	if err == nil {
		_, err = out.Write(append(text, '\n'))
	}
	if err != nil {
		panic(err)
	}
}

// largeSession writes a short transcript with one result of a size.
func largeSession(t testing.TB, projects string, size int) int {
	t.Helper()
	path := filepath.Join(projects, "-made", "made.jsonl")
	return appended(t, path, func(out *sink) {
		s := &transcript{talk: talking(3), out: out}
		s.exchange(1000)
		s.exchange(size)
		s.exchange(1000)
	})
}

// largeArchive writes a conversation with one message of a size.
func largeArchive(t testing.TB, dir string, size int) int {
	t.Helper()
	talk := talking(5)
	path := filepath.Join(dir, "01-window.md")
	return appended(t, path, func(out *sink) {
		fmt.Fprint(out, "<!-- window 1 (made): ChatGPT conversation "+
			"made, exported -->\n\n# made\n")
		for i, n := range []int{300, size, 300} {
			fmt.Fprintf(out, "\n### 2001-02-03T04:05:%02d  OPERATOR\n\n%s\n",
				i, talk.said(n))
		}
	})
}

// rollout writes a Codex session of about so many bytes.
func rollout(t testing.TB, home string, bytes int) int {
	t.Helper()
	id := fmt.Sprintf("00000000-0000-4000-8000-%012d", 1)
	path := filepath.Join(home, "sessions", "2001", "02", "03",
		"rollout-2001-02-03T04-05-06-"+id+".jsonl")
	return appended(t, path, func(out *sink) {
		talk := talking(11)
		line(out, map[string]any{"timestamp": talk.now(),
			"type": "session_meta", "payload": map[string]any{"id": id,
				"timestamp": talk.now(), "cwd": "/made",
				"cli_version": "1.0.0"}})
		for i := 1; out.n < bytes; i++ {
			result := 1000 + talk.r.Intn(8000)
			if i%seldom == 0 {
				result = big
			}
			turnOfCodex(out, talk, i, result)
		}
	})
}

// turnOfCodex is a question, a call, its output and an answer.
func turnOfCodex(out *sink, talk *talk, i, result int) {
	message := func(role, kind, text string) map[string]any {
		return map[string]any{"type": "message", "role": role,
			"content": []any{map[string]any{"type": kind, "text": text}}}
	}
	call := fmt.Sprintf("call_%d", i)
	for _, payload := range []map[string]any{
		message("user", "input_text", talk.said(200)),
		{"type": "function_call", "name": "shell", "call_id": call,
			"arguments": `{"command":["ls"]}`},
		{"type": "function_call_output", "call_id": call,
			"output": talk.said(result)},
		message("assistant", "output_text", talk.said(600)),
	} {
		line(out, map[string]any{"timestamp": talk.now(),
			"type": "response_item", "payload": payload})
	}
}

// chatted are the messages of a chat, of about so many bytes of words.
func chatted(talk *talk, bytes int) []any {
	var messages []any
	for i, total := 1, 0; total < bytes; i++ {
		size := 1000 + talk.r.Intn(8000)
		if i%(2*seldom) == 0 {
			size = big
		}
		kind := []string{"user", "gemini"}[i%2]
		messages = append(messages, map[string]any{
			"id": fmt.Sprint("m", i), "timestamp": talk.now(),
			"type": kind, "content": talk.said(size)})
		total += size
	}
	return messages
}

// chat writes a Gemini CLI session as one JSON document of about so many
// bytes, which is how it kept them before it wrote lines.
func chat(t testing.TB, home string, bytes int) int {
	t.Helper()
	dir := filepath.Join(home, ".gemini", "tmp", "made", "chats")
	talk := talking(13)
	messages := chatted(talk, bytes)
	text, err := json.Marshal(map[string]any{"sessionId": "made",
		"projectHash": "made", "startTime": talk.now(),
		"lastUpdated": talk.now(), "messages": messages})
	if err == nil {
		err = os.MkdirAll(dir, 0o700)
	}
	if err == nil {
		path := filepath.Join(dir, "session-2001-02-03T04-05-made.json")
		err = os.WriteFile(path, text, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	return len(text)
}
