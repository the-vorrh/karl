// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/vulture/generate"
)

// rollouts are the two forms codex writes.
var rollouts = []transcript{{codex: true}, {codex: true, legacy: true}}

// turning are the scenarios whose rollouts carry something between lines:
// calls and runs, reasoning, compactions and names.
var turning = []string{"compaction", "damaged", "names", "no-summary",
	"tools", "trailing-compaction", "unreadable-first"}

// TestEveryRolloutSplitAtEachLine reads rollouts in two parts, cut after
// every line, and finds what reading them whole gives.
//
//	tests: Source
//	behaviour: reading a rollout on after any line gives the whole's items
//	ft:id=karl.sessions.readon.every_rollout_split_at_each_line
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAChangedTranscriptIsReadAgain
//	added: 2026-12-23
func TestEveryRolloutSplitAtEachLine(t *testing.T) {
	t.Parallel()
	for _, name := range turning {
		for _, from := range rollouts {
			from.name = name
			splitAtEachLine(t, from, from.render(t,
				generate.SessionID(seed), generate.Plain(seed)))
		}
	}
}

// pick is one of a few made-up ids, so that they collide often.
func pick(random *rand.Rand) string {
	return fmt.Sprintf("made-up-%d", random.IntN(3))
}

// payloads are the kinds of line a made rollout is drawn from, each a
// line's type and its payload.
var payloads = []func(random *rand.Rand) (string, string){
	func(r *rand.Rand) (string, string) {
		return turnContext, `{"model":"` + pick(r) + `"}`
	},
	func(r *rand.Rand) (string, string) {
		kind := []string{userMessage, agentMessage}[r.IntN(2)]
		return eventMessage, fmt.Sprintf(
			`{"type":%q,"message":%q}`, kind, pick(r))
	},
	func(r *rand.Rand) (string, string) {
		kind := []string{"UserMessage", "AgentMessage"}[r.IntN(2)]
		return eventMessage, fmt.Sprintf(`{"type":"item_completed",`+
			`"item":{"type":%q,"content":[{"type":"Text","text":%q}]}}`,
			kind, pick(r))
	},
	func(r *rand.Rand) (string, string) {
		status := []string{"completed", "failed", "declined",
			"in_progress"}[r.IntN(4)]
		return eventMessage, fmt.Sprintf(`{"type":"item_completed",`+
			`"item":{"type":"CommandExecution","id":%q,"status":%q,`+
			`"exit_code":%d,"duration":{"secs":%d,"nanos":0}}}`,
			pick(r), status, r.IntN(3), r.IntN(3))
	},
	func(r *rand.Rand) (string, string) {
		kind := []string{"function_call", "custom_tool_call",
			shellCall}[r.IntN(3)]
		key := []string{"call_id", "id"}[r.IntN(2)]
		return responseItem, fmt.Sprintf(
			`{"type":%q,"name":"made-up",%q:%q}`, kind, key, pick(r))
	},
	func(r *rand.Rand) (string, string) {
		kind := []string{"function_call_output",
			"custom_tool_call_output"}[r.IntN(2)]
		return responseItem, fmt.Sprintf(
			`{"type":%q,"call_id":%q,"output":"ok"}`, kind, pick(r))
	},
	func(r *rand.Rand) (string, string) {
		return responseItem, `{"type":"reasoning","summary":` +
			`[{"type":"summary_text","text":"` + pick(r) + `"}]}`
	},
	func(r *rand.Rand) (string, string) {
		return usageRecord, []string{`{}`, `{"response_id":"made-up",` +
			`"usage":{"input_tokens":5,"output_tokens":1}}`}[r.IntN(2)]
	},
	func(r *rand.Rand) (string, string) {
		return eventMessage, []string{`{"type":"token_count"}`,
			fmt.Sprintf(`{"type":"token_count","info":{`+
				`"total_token_usage":{"input_tokens":%d},`+
				`"last_token_usage":{"input_tokens":%d}}}`,
				r.IntN(2), r.IntN(3))}[r.IntN(2)]
	},
	func(r *rand.Rand) (string, string) {
		return compactedLine, `{"message":"` + pick(r) + `"}`
	},
	func(r *rand.Rand) (string, string) {
		return eventMessage, `{"type":"context_compacted"}`
	},
	func(r *rand.Rand) (string, string) {
		return responseItem, `{"type":"message"}`
	},
}

// randomRollout is a rollout of lines drawn in any order, after the one
// that describes it, with now and then none that does.
func randomRollout(random *rand.Rand) []byte {
	var body bytes.Buffer
	line := func(n int, kind, payload string) {
		fmt.Fprintf(&body, `{"timestamp":"2026-10-01T09:%02d:00Z",`+
			`"type":%q,"payload":%s}`+"\n", n%60, kind, payload)
	}
	meta := fmt.Sprintf(`{"id":%q,"cwd":"/made-up","cli_version":"1.0",`+
		`"agent_nickname":"made-up"}`, generate.SessionID(seed))
	if random.IntN(8) != 0 {
		line(0, sessionMeta, meta)
	}
	for n := range 4 + random.IntN(30) {
		kind, payload := payloads[random.IntN(len(payloads))](random)
		if random.IntN(20) == 0 {
			kind, payload = sessionMeta, meta
		}
		line(n, kind, payload)
	}
	return body.Bytes()
}

// TestARandomRolloutReadInPartsIsReadWhole draws lines in any order, with
// calls that collide, repeat and go unanswered, and cuts them anywhere.
//
//	tests: Source
//	behaviour: reading any rollout in any parts gives the whole's items
//	ft:id=karl.sessions.readon.a_random_rollout_read_in_parts
//	ft:role=correctness
//	ft:inputs=seeded-rng:pcg
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAChangedTranscriptIsReadAgain
//	added: 2026-12-23
func TestARandomRolloutReadInPartsIsReadWhole(t *testing.T) {
	t.Parallel()
	for n := range uint64(150) {
		random := rand.New(rand.NewPCG(n, 31))
		body := randomRollout(random)
		cuts := cutsOf(random, body)
		got, _ := inParts(t, rollouts[0], body, cuts)
		if got != "" {
			t.Fatalf("seed %d, cuts %v: %s\n%s", n, cuts, got, body)
		}
	}
}

// claudeLines are the kinds of line a made Claude Code transcript is drawn
// from, with ids, times and sizes that collide often.
var claudeLines = []func(r *rand.Rand) (string, string){
	func(r *rand.Rand) (string, string) {
		return "user", `"message":{"role":"user","content":"` +
			pick(r) + `"}`
	},
	func(r *rand.Rand) (string, string) {
		return "assistant", replied(fmt.Sprintf(`[{"type":"tool_use",`+
			`"id":%q,"name":"Bash","input":{}}]`, pick(r)))
	},
	func(r *rand.Rand) (string, string) {
		return "user", fmt.Sprintf(`"message":{"role":"user",`+
			`"content":[{"type":"tool_result","tool_use_id":%q,`+
			`"content":"ok"}]}`, pick(r))
	},
	func(r *rand.Rand) (string, string) {
		return "system", fmt.Sprintf(`"subtype":"compact_boundary",`+
			`"compactMetadata":{"preservedMessages":{"uuids":[%q,%q]}}`,
			pick(r), pick(r))
	},
	func(r *rand.Rand) (string, string) {
		return "user", `"version":"1.0","isCompactSummary":true,` +
			`"message":{"role":"user","content":"made-up summary"}`
	},
	func(r *rand.Rand) (string, string) {
		return "attachment", `"version":"` + pick(r) + `"`
	},
}

// randomTranscript draws lines in any order, after a first one.
func randomTranscript(random *rand.Rand) []byte {
	lines := [][]byte{[]byte(spokenLine("made-up-open", 0, "made-up"))}
	for range 4 + random.IntN(30) {
		kind, rest := claudeLines[random.IntN(len(claudeLines))](random)
		lines = append(lines,
			[]byte(made(kind, pick(random), random.IntN(3), rest)))
	}
	return bytes.Join(slices.Clip(lines), nil)
}

// TestCollidingLinesReadInPartsAreReadWhole draws lines that share ids,
// times and sizes, so that copies, calls and compactions fall anyhow.
//
//	tests: Source
//	behaviour: reading colliding lines in any parts gives the whole's items
//	ft:id=karl.sessions.readon.colliding_lines_read_in_parts
//	ft:role=correctness
//	ft:inputs=seeded-rng:pcg
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAChangedTranscriptIsReadAgain
//	added: 2026-12-23
func TestCollidingLinesReadInPartsAreReadWhole(t *testing.T) {
	t.Parallel()
	for n := range uint64(150) {
		random := rand.New(rand.NewPCG(n, 37))
		body := randomTranscript(random)
		cuts := cutsOf(random, body)
		got, _ := inParts(t, transcript{}, body, cuts)
		if got != "" {
			t.Fatalf("seed %d, cuts %v: %s\n%s", n, cuts, got, body)
		}
	}
}

// kept are transcripts that a saved state once got wrong: each is cut
// before its last lines.
var kept = map[string]struct {
	from transcript
	read string
	then string
}{
	// The turn passed over leaves only a finding, which karl holds for a
	// later line.
	"a finding held over the cut": {from: rollouts[0],
		read: rolloutStart + rolloutLine(1, eventMessage,
			`{"type":"item_completed","item":{"type":"AgentMessage",`+
				`"content":[{"type":"Text","text":"made-up"}]}}`) +
			rolloutLine(2, eventMessage, `{"type":"context_compacted"}`) +
			rolloutLine(3, eventMessage,
				`{"type":"user_message","message":"made-up"}`),
		then: rolloutLine(4, eventMessage,
			`{"type":"context_compacted"}`)},
	// A later line has the waiting compaction's uuid, and is the one a
	// later compaction keeps.
	"a waiting compaction before its uuid again": {
		read: spokenLine("made-up-open", 0, "made-up") +
			made("system", "made-up-fold", 1,
				`"subtype":"compact_boundary"`) +
			made("attachment", "made-up-fold", 2, `"version":"1.0"`),
		then: made("system", "made-up-second", 3,
			`"subtype":"compact_boundary","compactMetadata":`+
				`{"preservedMessages":{"uuids":["made-up-fold"]}}`)},
	// A run that names no open call goes to the only one there is, which
	// a turn_context decides.
	"a run given to the one call open since the context": {
		from: rollouts[0],
		read: rolloutStart + callLine(1, "made-up-before") +
			rolloutLine(2, turnContext, `{"model":"made-up"}`) +
			callLine(3, "made-up-after") +
			rolloutLine(4, eventMessage, `{"type":"item_completed",`+
				`"item":{"type":"CommandExecution","id":"made-up-run",`+
				`"status":"failed","exit_code":2}}`),
		then: rolloutLine(5, responseItem, `{"type":`+
			`"function_call_output","call_id":"made-up-after",`+
			`"output":"ok"}`)},
	// Vulture reads a line only when its type and subtype are both as its
	// rules give them, and another settles nothing.
	"a turn with a subtype settles no compaction": {
		read: spokenLine("made-up-open", 0, "made-up") +
			made("system", "made-up-fold", 1,
				`"subtype":"compact_boundary"`) +
			made("user", "made-up-odd", 2, `"subtype":"made-up",`+
				`"message":{"role":"user","content":"made-up"}`),
		then: spokenLine("made-up-said", 3, "made-up")},
	"a summary with a payload type settles no compaction": {
		from: rollouts[0],
		read: rolloutStart +
			rolloutLine(1, eventMessage, `{"type":"context_compacted"}`) +
			rolloutLine(2, compactedLine,
				`{"type":"made-up","message":"made-up"}`),
		then: rolloutLine(3, eventMessage,
			`{"type":"user_message","message":"made-up"}`)},
	"a compaction waiting on the first line": {
		read: made("system", "made-up-fold", 0,
			`"subtype":"compact_boundary"`) +
			made("attachment", "made-up-note", 1, `"version":"1.0"`),
		then: spokenLine("made-up-said", 2, "made-up")},
}

// rolloutLine is one hand-written line of a rollout.
func rolloutLine(minute int, kind, payload string) string {
	return fmt.Sprintf(`{"timestamp":"2026-10-01T09:%02d:00Z",`+
		`"type":%q,"payload":%s}`+"\n", minute, kind, payload)
}

// callLine is a line that calls a made-up tool.
func callLine(minute int, id string) string {
	return rolloutLine(minute, responseItem,
		`{"type":"function_call","name":"made-up","call_id":"`+id+`"}`)
}

// rolloutStart is the line a rollout opens with.
var rolloutStart = rolloutLine(0, sessionMeta, fmt.Sprintf(
	`{"id":%q,"cli_version":"1.0"}`, generate.SessionID(seed)))

// TestWhatStandsAtTheCutIsKept reads cases where something not yet given
// or settled stands at the cut.
//
//	tests: Source
//	behaviour: keeps what is unsettled at the place a read stopped
//	ft:id=karl.sessions.readon.what_stands_at_the_cut_is_kept
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAChangedTranscriptIsReadAgain
//	added: 2026-12-23
func TestWhatStandsAtTheCutIsKept(t *testing.T) {
	t.Parallel()
	for name, c := range kept {
		body := []byte(c.read + c.then)
		got, again := inParts(t, c.from, body, []int{len(c.read)})
		if got != "" || again != 1 {
			t.Errorf("%s: %d from the start: %s", name, again, got)
		}
	}
}

// rolloutRewrites change one line of a rollout already read, keeping its
// length.
var rolloutRewrites = map[string][2]string{
	"first line":     {`"cli_version":"1.0"`, `"cli_version":"2.0"`},
	"looked-up call": {`"call_id":"made-up-old"`, `"call_id":"made-up-new"`},
}

// TestAChangedRolloutIsReadAgain starts at the beginning when a line that
// would be handed back is not as it was.
//
//	tests: Source
//	behaviour: reads from the start a rollout rewritten behind the place
//	ft:id=karl.sessions.readon.a_changed_rollout_is_read_again
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestARandomRolloutReadInPartsIsReadWhole
//	added: 2026-12-23
func TestAChangedRolloutIsReadAgain(t *testing.T) {
	t.Parallel()
	output := `{"type":"function_call_output","call_id":"made-up-old",` +
		`"output":"ok"}`
	read := rolloutStart +
		rolloutLine(1, responseItem, `{"type":"function_call",`+
			`"name":"made-up","call_id":"made-up-old"}`) +
		rolloutLine(2, responseItem, output) +
		rolloutLine(3, eventMessage, `{"type":"agent_message",`+
			`"message":"`+strings.Repeat("z", 2*tailSize)+`"}`)
	for name, change := range rolloutRewrites {
		of := &reader{from: rollouts[0], index: memory(t)}
		of.read(t, []byte(read))
		now := []byte(strings.Replace(read, change[0], change[1], 1) +
			rolloutLine(4, responseItem, output))
		got := of.read(t, now)
		whole := of.from.open(t, generate.SessionID(seed), now).items(t)
		if diff := differ(once(whole), once(got)); of.again != 2 ||
			diff != "" {
			t.Errorf("%s: %d from the start: %s", name, of.again, diff)
		}
	}
}
