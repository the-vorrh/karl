package export

// How each of vulture's events is written as a message.

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// messages are what one event is written as, which may be none. They are
// good until the next is asked for.
func (w *writing) messages(s store.Stored) []*message {
	of := s.Event
	switch {
	case of.HasTurn():
		return w.turn(s, of.GetTurn())
	case of.HasCall():
		return append(w.said[:0], w.call(s, of.GetCall()))
	case of.HasResult():
		return append(w.said[:0], w.result(s, of.GetResult()))
	}
	w.unplaced(of)
	return nil
}

// unplaced counts an event the format has no message for.
func (w *writing) unplaced(of *vulturev1.Event) {
	switch {
	case of.HasBoundary():
		w.counts.left(leftBoundary)
	case of.HasFinding():
		w.counts.left(leftFinding)
	case of.HasRecord():
		w.counts.left(leftRecord)
	case of.HasRefusal():
		w.counts.left(leftRefusal)
	case of.HasUsage():
		w.counts.left(leftUsage)
	case of.HasName():
		w.name(of.GetName())
	}
}

// name counts a name. The conversation's title is the present one.
func (w *writing) name(of *vulturev1.Name) {
	if of.GetKind() == vulturev1.NameKind_NAME_KIND_AGENT {
		w.counts.left(leftName)
		return
	}
	w.counts.left(leftSuper)
}

// begun is a message of an event, by an author.
func (w *writing) begun(s store.Stored, role, tool string) *message {
	m := w.message()
	m.ID, m.Created = w.messageID(s.Ref), w.stamp(s.Time)
	m.Author = author{Role: role, Name: tool}
	m.Status, m.Recipient = finished, toAll
	return m
}

// roles are the format's words for vulture's.
var roles = map[vulturev1.Role]string{
	vulturev1.Role_ROLE_USER:      "user",
	vulturev1.Role_ROLE_ASSISTANT: "assistant",
	vulturev1.Role_ROLE_SYSTEM:    "system",
}

// shown are the kinds of turn a reader of the format would show. The rest
// are hidden from view. A subagent's turns are all of the sidechain kind,
// and its conversation is its own, so they are shown.
var shown = map[vulturev1.TurnKind]bool{
	vulturev1.TurnKind_TURN_KIND_UNSPECIFIED: true,
	vulturev1.TurnKind_TURN_KIND_PLAIN:       true,
	vulturev1.TurnKind_TURN_KIND_TYPED:       true,
	vulturev1.TurnKind_TURN_KIND_TOOL_USE:    true,
	vulturev1.TurnKind_TURN_KIND_SIDECHAIN:   true,
}

// notice reports a turn with no role that a program or another agent sent.
// The format has only the user to give it to, whose words it is not.
func notice(e *vulturev1.Event) bool {
	if e.GetTurn().GetRole() != vulturev1.Role_ROLE_UNSPECIFIED {
		return false
	}
	switch stream.Said(e) {
	case stream.Harness, stream.Agent, stream.Unknown:
		return true
	}
	return false
}

// implied is the kind a reader takes a shown turn to be, from its role.
func implied(role string) vulturev1.TurnKind {
	if role == "user" {
		return vulturev1.TurnKind_TURN_KIND_TYPED
	}
	return vulturev1.TurnKind_TURN_KIND_PLAIN
}

// turn is a turn's thinking, when it has any, and its words and files.
func (w *writing) turn(s store.Stored, t *vulturev1.Turn) []*message {
	role, known := roles[t.GetRole()]
	if !known {
		role = "user"
		w.counts.changed(changedRole)
	}
	words := w.begun(s, role, "")
	words.Content = content{Type: "text", Parts: t.GetTexts()}
	if words.Content.Parts == nil {
		words.Content.Parts = words.one[:0]
	}
	words.Metadata.Attachments = files(s, t.GetAttachments())
	w.marks(words, s)
	thinking := t.GetThinking()
	if len(thinking) == 0 {
		return append(w.said[:0], words)
	}
	thought := w.thoughts(s, words, thinking)
	if len(t.GetTexts()) == 0 && len(t.GetAttachments()) == 0 {
		thought.ID = words.ID
		return append(w.said[:0], thought)
	}
	w.counts.changed(changedSplit)
	return append(w.said[:0], thought, words)
}

// marks puts a turn's model on its message, hides what should be, and
// counts what of it has no place.
func (w *writing) marks(m *message, s store.Stored) {
	t := s.Event.GetTurn()
	m.Metadata.Model = t.GetModel()
	switch {
	case !shown[t.GetKind()], notice(s.Event):
		m.Metadata.Hidden = true
		w.counts.changed(changedKind)
	case t.GetKind() != implied(m.Author.Role):
		w.counts.changed(changedUntold)
	}
	if t.GetEffort() != "" {
		w.counts.left(leftEffort)
	}
	if t.HasInputTokens() || t.HasOutputTokens() {
		w.counts.left(leftTokens)
	}
}

// thoughts is the message of a turn's thinking, under its own id.
func (w *writing) thoughts(
	s store.Stored, words *message, thinking []string,
) *message {
	m := w.begun(s, words.Author.Role, "")
	m.ID, m.Metadata = ThinkingID(s.Ref), words.Metadata
	m.Metadata.Attachments = nil
	m.Content = content{Type: "thoughts"}
	for _, block := range thinking {
		m.Content.Thoughts = append(m.Content.Thoughts,
			thought{Content: block})
	}
	return m
}

// files are attachments by type, name and size.
func files(s store.Stored, all []*vulturev1.Attachment) []attachment {
	var out []attachment
	for i, a := range all {
		n := strconv.Itoa(i)
		id := idOf(s.Ref + "/file/" + n + "/" + a.GetName())
		out = append(out, attachment{ID: id, Name: a.GetName(),
			Mime: a.GetMimeType(), Size: a.GetBytes()})
	}
	return out
}

// call is the model's message to a tool, holding its input.
func (w *writing) call(s store.Stored, c *vulturev1.Call) *message {
	w.counts.left(leftCallID)
	m := w.begun(s, "assistant", "")
	m.Recipient = c.GetTool()
	if m.Recipient == "" || m.Recipient == toAll {
		m.Recipient = "tool"
	}
	m.text = c.GetInput()
	m.Content = content{Type: "code", Language: "json", Text: &m.text}
	return m
}

// result is a tool's message. ChatGPT marks a failure by its content type.
func (w *writing) result(s store.Stored, r *vulturev1.Result) *message {
	tool, known := w.tools[r.GetCallId()]
	if !known {
		w.counts.changed(changedTool)
	}
	m := w.begun(s, "tool", tool)
	words := w.words(m, r.GetContent())
	m.Content = content{Type: "text", Parts: words}
	if failed(r) {
		m.text = strings.Join(words, "\n\n")
		m.Content = content{Type: "system_error", Name: "error",
			Text: &m.text}
	}
	m.Metadata.Attachments = files(s, r.GetAttachments())
	w.unkept(r)
	return m
}

// failed reports a result that says the tool failed.
func failed(r *vulturev1.Result) bool {
	return r.GetError() ||
		r.GetStatus() == vulturev1.ResultStatus_RESULT_STATUS_ERROR
}

// unkept counts what of a result has no place.
func (w *writing) unkept(r *vulturev1.Result) {
	if r.HasExitCode() {
		w.counts.left(leftExit)
	}
	if r.HasDuration() {
		w.counts.left(leftDuration)
	}
	if r.GetStatus() == vulturev1.ResultStatus_RESULT_STATUS_CANCELLED {
		w.counts.changed(changedStatus)
	}
}

// words are the words of a result's content: a string, the text of each
// text block, or content that is no JSON, as it stands. A block of another
// kind is given as its JSON, and so is JSON that is none of these.
func (w *writing) words(m *message, raw string) []string {
	if raw == "" {
		return m.one[:0]
	}
	bare := strings.Trim(raw, " \t\r\n")
	if text, ok := w.unquoted(bare); ok {
		m.one[0] = text
		return m.one[:]
	}
	switch {
	case bare == "null":
		m.one[0] = ""
	case !w.valid(raw):
		m.one[0] = raw
	case bare[0] != '[':
		w.counts.changed(changedBlock)
		m.one[0] = raw
	default:
		return w.blocks(raw)
	}
	return m.one[:]
}

// valid reports whether raw is one JSON value and no more.
func (w *writing) valid(raw string) bool {
	w.rest(raw)
	if w.dec.SkipValue() != nil {
		return false
	}
	_, err := w.dec.ReadToken()
	return errors.Is(err, io.EOF)
}

// blocks are the words of each block of a list, which is valid.
func (w *writing) blocks(raw string) []string {
	out := []string{}
	w.rest(raw)
	// Neither can fail on what is valid and begins a list.
	_, _ = w.dec.ReadToken()
	for w.dec.PeekKind() != jsontext.KindEndArray {
		// What is valid has a value here.
		block, _ := w.dec.ReadValue()
		out = append(out, w.block(block))
	}
	return out
}

// block is one block of a result's content as words.
func (w *writing) block(raw jsontext.Value) string {
	var of struct {
		Type string  `json:"type"`
		Text *string `json:"text"`
	}
	if json.Unmarshal(raw, &of) == nil && of.Type == "text" &&
		of.Text != nil {
		return *of.Text
	}
	w.counts.changed(changedBlock)
	return string(raw)
}
