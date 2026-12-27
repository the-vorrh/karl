// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"slices"
	"testing"
	"time"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// madeAt is the time of the events built by hand.
var madeAt = timestamppb.New(time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC))

// place is the cite of an event built by hand.
func place() *vulturev1.Cite {
	cite := new(vulturev1.Cite)
	cite.SetSession("made-up")
	cite.SetLine(3)
	cite.SetRecord("made-up-record")
	return cite
}

// byHand is one event of each case that is given, by name.
func byHand() map[string]*vulturev1.Event {
	id, words, name := "made-up-call", "made-up words", "made-up name"
	kind := vulturev1.NameKind_NAME_KIND_AGENT
	finding := vulturev1.FindingKind_FINDING_KIND_MISTYPED
	cite := place()
	return map[string]*vulturev1.Event{
		"turn": built1(vulturev1.Event_builder{Turn: vulturev1.
			Turn_builder{Cite: cite, Time: madeAt,
			Texts:    []string{words},
			Thinking: []string{"made-up thought"}}.Build()}),
		"call": built1(vulturev1.Event_builder{Call: vulturev1.
			Call_builder{Cite: cite, Time: madeAt, Id: &id,
			Tool: &name, Input: &words}.Build()}),
		"result": built1(vulturev1.Event_builder{Result: vulturev1.
			Result_builder{Cite: cite, Time: madeAt, CallId: &id,
			Content: &words}.Build()}),
		"name": built1(vulturev1.Event_builder{Name: vulturev1.
			Name_builder{Cite: cite, Kind: &kind, Text: &name}.Build()}),
		"refusal": built1(vulturev1.Event_builder{Refusal: vulturev1.
			Refusal_builder{Cite: cite, Time: madeAt,
			Code: &name}.Build()}),
		"finding": built1(vulturev1.Event_builder{Finding: vulturev1.
			Finding_builder{Cite: cite, Kind: &finding,
			Field: &name}.Build()}),
		"record": built1(vulturev1.Event_builder{Record: vulturev1.
			Record_builder{Cite: cite, Time: madeAt, Cwd: &words,
			GitBranch: &name, Version: &id}.Build()}),
		"boundary": built1(vulturev1.Event_builder{Boundary: vulturev1.
			Boundary_builder{Cite: cite, Time: madeAt}.Build()}),
	}
}

// built1 builds an event.
func built1(from vulturev1.Event_builder) *vulturev1.Event {
	return from.Build()
}

// listedFields are the fields a key is made from, as docs/reading.md lists
// them, said here apart from the code they check.
var listedFields = []protoreflect.FullName{
	"vulture.v1.Turn.texts", "vulture.v1.Turn.thinking",
	"vulture.v1.Call.tool", "vulture.v1.Call.input",
	"vulture.v1.Result.content",
	"vulture.v1.Name.kind", "vulture.v1.Name.text",
	"vulture.v1.Refusal.code",
	"vulture.v1.Finding.kind", "vulture.v1.Finding.field",
	"vulture.v1.Record.cwd", "vulture.v1.Record.git_branch",
	"vulture.v1.Record.version", "vulture.v1.Record.withdrawn",
}

// callIDs name a call. They are in a key beside what was said.
var callIDs = []protoreflect.FullName{
	"vulture.v1.Call.id", "vulture.v1.Result.call_id",
}

// keyedOn are the platforms whose keys are checked. Codex also names a
// record by its time.
var keyedOn = []string{claude, codex, "crush"}

// keyOf is the key a fresh reading gives an event.
func keyOf(platform string, of *vulturev1.Event) string {
	return newChooser(platform, "made-up").key(of)
}

// body is the message an event holds.
func body(of *vulturev1.Event) protoreflect.Message {
	whole := of.ProtoReflect()
	set := whole.WhichOneof(whole.Descriptor().Oneofs().ByName("of"))
	return whole.Mutable(set).Message()
}

// other is a value of a field's kind that is not the one it has.
func other(field protoreflect.FieldDescriptor,
	was protoreflect.Value) protoreflect.Value {
	switch field.Kind() {
	case protoreflect.BoolKind:
		return protoreflect.ValueOfBool(!was.Bool())
	case protoreflect.StringKind:
		return protoreflect.ValueOfString(was.String() + "x")
	case protoreflect.BytesKind:
		return protoreflect.ValueOfBytes([]byte("x"))
	case protoreflect.Int64Kind:
		return protoreflect.ValueOfInt64(was.Int() + 1)
	case protoreflect.Int32Kind:
		return protoreflect.ValueOfInt32(int32(was.Int()) + 1)
	case protoreflect.DoubleKind:
		return protoreflect.ValueOfFloat64(was.Float() + 1)
	case protoreflect.EnumKind:
		values := field.Enum().Values()
		last := values.Get(values.Len() - 1).Number()
		if was.Enum() == last {
			last = values.Get(values.Len() - 2).Number()
		}
		return protoreflect.ValueOfEnum(last)
	}
	panic("no other value for a " + field.Kind().String())
}

// change gives a field a value it did not have: a new value, one more in a
// list, or every field within a message.
func change(message protoreflect.Message,
	field protoreflect.FieldDescriptor, depth int) {
	switch {
	case field.IsList():
		list := message.Mutable(field).List()
		added := list.NewElement()
		if field.Kind() != protoreflect.MessageKind {
			added = other(field, added)
		}
		list.Append(added)
	case field.Kind() == protoreflect.MessageKind:
		within := message.Mutable(field).Message()
		fields := within.Descriptor().Fields()
		for i := 0; depth < 2 && i < fields.Len(); i++ {
			change(within, fields.Get(i), depth+1)
		}
	default:
		message.Set(field, other(field, message.Get(field)))
	}
}

// changed is a copy of an event with one field of its body changed.
func changed(of *vulturev1.Event,
	field protoreflect.FieldDescriptor) *vulturev1.Event {
	made, _ := proto.Clone(of).(*vulturev1.Event)
	change(body(made), field, 0)
	return made
}

// fieldsOf are every field vulture has for an event's body, this version or
// a later one.
func fieldsOf(of *vulturev1.Event) []protoreflect.FieldDescriptor {
	fields := body(of).Descriptor().Fields()
	var made []protoreflect.FieldDescriptor
	for i := range fields.Len() {
		made = append(made, fields.Get(i))
	}
	return made
}

// namesRecord reports whether a field says which record an event is on,
// which a key holds beside what was said. A cite's own test is below.
func namesRecord(platform string,
	field protoreflect.FieldDescriptor) bool {
	return field.Name() == "cite" ||
		platform == codex && field.Name() == "time"
}

// TestAKeyChangesOnlyWithWhatWasSaid changes each field of each case in
// turn, and finds the key moved by the listed ones and no other.
//
//	tests: chooser.key
//	behaviour: moves a key for the listed fields and no other
//	ft:id=karl.sessions.content.a_key_changes_only_with_what_was_said
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestAKeyChangesOnlyWithWhatWasSaid(t *testing.T) {
	t.Parallel()
	for name, event := range byHand() {
		for _, field := range fieldsOf(event) {
			for _, platform := range keyedOn {
				checkMoved(t, name, platform, event, field)
			}
		}
	}
}

// checkMoved checks what changing one field does to one platform's key.
func checkMoved(t *testing.T, name, platform string, event *vulturev1.Event,
	field protoreflect.FieldDescriptor) {
	t.Helper()
	if namesRecord(platform, field) {
		return
	}
	want := slices.Contains(listedFields, field.FullName()) ||
		slices.Contains(callIDs, field.FullName())
	got := keyOf(platform, event) !=
		keyOf(platform, changed(event, field))
	if got != want {
		t.Errorf("%s %s: changing %s moved the key: %v", platform, name,
			field.Name(), got)
	}
}

// TestEveryListedFieldIsAField fails if vulture renames one, which would
// leave the lists above checking nothing.
//
//	tests: listedFields
//	behaviour: finds every listed field in vulture's events
//	ft:id=karl.sessions.content.every_listed_field_is_a_field
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=census
//	added: 2026-12-22
func TestEveryListedFieldIsAField(t *testing.T) {
	t.Parallel()
	var found []protoreflect.FullName
	for _, event := range byHand() {
		for _, field := range fieldsOf(event) {
			found = append(found, field.FullName())
		}
	}
	for _, each := range slices.Concat(listedFields, callIDs) {
		if !slices.Contains(found, each) {
			t.Errorf("no field %s", each)
		}
	}
}

// TestAKeyIgnoresWhereACiteSays changes each part of an event's cite but
// the record's id.
//
//	tests: chooser.key
//	behaviour: ignores every part of a cite but the record id
//	ft:id=karl.sessions.content.a_key_ignores_where_a_cite_says
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestAKeyIgnoresWhereACiteSays(t *testing.T) {
	t.Parallel()
	fields := place().ProtoReflect().Descriptor().Fields()
	for name, event := range byHand() {
		for i := range fields.Len() {
			made, _ := proto.Clone(event).(*vulturev1.Event)
			cite := citeOf(made).ProtoReflect()
			change(cite, fields.Get(i), 0)
			record := fields.Get(i).Name() == "record"
			for _, platform := range keyedOn {
				if (keyOf(platform, made) != keyOf(platform, event)) !=
					record {
					t.Errorf("%s %s: cite %s", platform, name,
						fields.Get(i).Name())
				}
			}
		}
	}
}

// TestATextIsNotAThought tells apart the same words said and thought.
//
//	tests: content
//	behaviour: writes words said and words thought apart
//	ft:id=karl.sessions.content.a_text_is_not_a_thought
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestATextIsNotAThought(t *testing.T) {
	t.Parallel()
	said, thought := new(vulturev1.Turn), new(vulturev1.Turn)
	said.SetTexts([]string{"made-up"})
	thought.SetThinking([]string{"made-up"})
	a := built1(vulturev1.Event_builder{Turn: said})
	b := built1(vulturev1.Event_builder{Turn: thought})
	if content(a) == content(b) {
		t.Error("they are written alike")
	}
}
