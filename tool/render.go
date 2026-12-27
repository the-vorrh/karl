package tool

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/the-vorrh/karl/store"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// sessionMost holds a session's id on a header.
const sessionMost = 80

// without is a copy of a message with some fields cleared, those it has.
func without(m proto.Message, names ...protoreflect.Name) proto.Message {
	c := proto.Clone(m)
	r := c.ProtoReflect()
	for _, name := range names {
		if f := r.Descriptor().Fields().ByName(name); f != nil {
			r.Clear(f)
		}
	}
	return c
}

// rest is what is left of a message as JSON, or empty. Its spacing is
// made even, since protojson's is left to chance.
func rest(m proto.Message) string {
	encoded, err := protojson.Marshal(m)
	if err != nil {
		return "unreadable: " + err.Error()
	}
	var out bytes.Buffer
	if err := json.Compact(&out, encoded); err != nil {
		return string(encoded)
	}
	if out.String() == "{}" {
		return ""
	}
	return out.String()
}

// bookkeeping are an event's own cite and size. The header says where it
// is, so they are left out unless every field is asked for.
var bookkeeping = []protoreflect.Name{"cite", "bytes"}

// fields is a message without what the header says, or the bookkeeping
// unless it is wanted.
func fields(
	m proto.Message, full bool, said ...protoreflect.Name,
) string {
	if !full {
		said = append(said, bookkeeping...)
	}
	return rest(without(m, said...))
}

// parts are what an event says and, after it, what else it holds.
func parts(e *vulturev1.Event, full bool) []string {
	switch {
	case e.HasTurn():
		t := e.GetTurn()
		thought := ""
		if len(t.GetThinking()) > 0 {
			thought = "[thinking]\n" +
				strings.Join(t.GetThinking(), "\n")
		}
		return []string{strings.Join(t.GetTexts(), "\n"), thought,
			fields(t, full, "texts", "thinking", "time", "role",
				"kind")}
	case e.HasCall():
		c := e.GetCall()
		return []string{c.GetInput(),
			fields(c, full, "input", "tool", "time")}
	case e.HasResult():
		r := e.GetResult()
		return []string{r.GetContent(),
			fields(r, full, "content", "time")}
	}
	of := e.ProtoReflect().Descriptor().Oneofs().ByName("of")
	set := e.ProtoReflect().WhichOneof(of)
	if set == nil {
		return nil
	}
	inside := e.ProtoReflect().Get(set).Message().Interface()
	return []string{fields(inside, full)}
}

// body is an event's words, made safe, keeping their lines.
func body(e *vulturev1.Event, full bool) string {
	var kept []string
	for _, part := range parts(e, full) {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return clean(strings.Join(kept, "\n"))
}

// sortOf says what an event is, in a word or two.
func (q *question) sortOf(s store.Stored) string {
	e := s.Event
	switch {
	case e.HasTurn():
		return q.sortOfTurn(s)
	case e.HasCall():
		return "call " + label(e.GetCall().GetTool(), toolMost)
	case e.HasResult():
		return resultOf(e.GetResult())
	}
	of := e.ProtoReflect().Descriptor().Oneofs().ByName("of")
	set := e.ProtoReflect().WhichOneof(of)
	if set == nil {
		return "nothing"
	}
	return string(set.Name())
}

// resultOf says whether a call failed, and with what exit code when it
// gave one.
func resultOf(r *vulturev1.Result) string {
	text := "result"
	if r.GetError() {
		text += " failed"
	}
	if r.GetExitCode() != 0 {
		text += fmt.Sprintf(" exit %d", r.GetExitCode())
	}
	return text
}

// header names an event in full: cite, time, who, what it is, and the
// session it is in, which pull will take.
func (q *question) header(s store.Stored, mark string) string {
	h := q.holder(s)
	line := mark + short(s) + " " + q.date(s.Time) + " " + who(h) + " " +
		q.sortOf(s)
	if s.Medium != "" {
		line += " via " + label(s.Medium, toolMost)
	}
	return line + " · " + label(h.Session.Key, sessionMost) + "\n"
}
