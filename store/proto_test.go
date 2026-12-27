// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"pgregory.net/rapid"
)

// anyText is a string of any sort that protobuf accepts.
func anyText() *rapid.Generator[string] {
	return rapid.OneOf(rapid.Just(""), rapid.Just("a\x00b"),
		rapid.Just("é é \U0001F600"), rapid.StringN(0, 40, -1))
}

// scalar draws a value for a field that is not a message.
func scalar(
	t *rapid.T, f protoreflect.FieldDescriptor,
) protoreflect.Value {
	switch f.Kind() {
	case protoreflect.StringKind:
		return protoreflect.ValueOfString(anyText().Draw(t, "s"))
	case protoreflect.BytesKind:
		return protoreflect.ValueOfBytes(
			rapid.SliceOfN(rapid.Byte(), 0, 20).Draw(t, "b"))
	case protoreflect.BoolKind:
		return protoreflect.ValueOfBool(rapid.Bool().Draw(t, "v"))
	case protoreflect.EnumKind:
		return protoreflect.ValueOfEnum(protoreflect.EnumNumber(
			rapid.Int32Range(-3, 300).Draw(t, "e")))
	case protoreflect.Int64Kind:
		return protoreflect.ValueOfInt64(rapid.Int64().Draw(t, "i"))
	case protoreflect.Int32Kind:
		return protoreflect.ValueOfInt32(rapid.Int32().Draw(t, "i"))
	case protoreflect.DoubleKind:
		return protoreflect.ValueOfFloat64(rapid.Float64().Draw(t, "d"))
	}
	t.Fatalf("no values are drawn for %s", f.FullName())
	return protoreflect.Value{}
}

// fill sets some fields of any message. A field set to its empty value is
// not one left unset, and both come up.
func fill(t *rapid.T, m protoreflect.Message, depth int) {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if !rapid.Bool().Draw(t, string(f.Name())) {
			continue
		}
		switch {
		case f.IsList():
			fillList(t, f, m.Mutable(f).List(), depth)
		case f.Kind() == protoreflect.MessageKind:
			child := m.Mutable(f).Message()
			if depth < 2 {
				fill(t, child, depth+1)
			}
		default:
			m.Set(f, scalar(t, f))
		}
	}
}

// fillList appends a few values to a repeated field.
func fillList(
	t *rapid.T, f protoreflect.FieldDescriptor,
	list protoreflect.List, depth int,
) {
	for range rapid.IntRange(0, 3).Draw(t, "length") {
		if f.Kind() != protoreflect.MessageKind {
			list.Append(scalar(t, f))
			continue
		}
		child := list.NewElement()
		fill(t, child.Message(), depth+1)
		list.Append(child)
	}
}

// cases is how many sorts of event there are, counting one with nothing set.
var cases = (&vulturev1.Event{}).ProtoReflect().Descriptor().Oneofs().
	ByName("of").Fields().Len() + 1

// anyEvent draws an event of one of the nine cases, or of none for n zero,
// sometimes with a field that this vulture does not know.
func anyEvent(t *rapid.T, n int) *vulturev1.Event {
	e := &vulturev1.Event{}
	m := e.ProtoReflect()
	cases := m.Descriptor().Oneofs().ByName("of").Fields()
	if n == 0 {
		return e
	}
	body := m.Mutable(cases.Get(n - 1)).Message()
	fill(t, body, 0)
	if rapid.Bool().Draw(t, "unknown") {
		extra := protowire.AppendTag(nil, 900, protowire.BytesType)
		body.SetUnknown(protowire.AppendString(extra, "from the future"))
	}
	return e
}

// cited is the event as reading it should give it: as it was, but that a
// cite's session, where set, is the holder's.
func cited(e *vulturev1.Event, session string) *vulturev1.Event {
	want, _ := proto.Clone(e).(*vulturev1.Event)
	if c := ownCite(want); c != nil && c.HasSession() {
		c.SetSession(session)
	}
	return want
}

// anyItem draws an item around an event of one case, at any time and by any
// medium.
func anyItem(t *rapid.T, key string, n int) stream.Item {
	in := stream.Item{Key: key, Position: rapid.Int64().Draw(t, "position"),
		Medium: anyText().Draw(t, "medium"), Event: anyEvent(t, n)}
	if rapid.Bool().Draw(t, "timed") {
		seconds := rapid.Int64Range(-5e10, 2e11).Draw(t, "seconds")
		nanos := rapid.Int64Range(0, 999_999_999).Draw(t, "nanos")
		in.Time = time.Unix(seconds, nanos)
	}
	return in
}

// same checks that a stored event is the item that was put.
func same(t *rapid.T, got Stored, in stream.Item) {
	want := cited(in.Event, "id-a")
	if !proto.Equal(got.Event, want) {
		t.Fatalf("got %v, want %v", got.Event, want)
	}
	when := in.Time
	if !when.IsZero() {
		when = when.UTC().Truncate(time.Microsecond)
	}
	if got.Time != when || got.Medium != in.Medium ||
		got.Ref != hex.EncodeToString(refOf(in.Key)) {
		t.Fatalf("row is %v %q %s", got.Time, got.Medium, got.Ref)
	}
}

// TestEveryEventComesBack puts arbitrary vulture events of every case and
// reads each back equal to what was put, but for the cite.
//
//	tests: Store.Put, Store.After
//	behaviour: gives back any vulture event but for its cite's holder
//	ft:id=karl.store.proto.every_event_comes_back
//	ft:role=property
//	ft:inputs=seeded-rng:rapid
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-by=TestPutRefusesWhatItCannotKeep
//	added: 2026-12-22
func TestEveryEventComesBack(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	n, last := 0, int64(0)
	rapid.Check(t, func(r *rapid.T) {
		var items []stream.Item
		for c := range cases {
			n++
			items = append(items, anyItem(r, fmt.Sprint(n), c))
		}
		put(t, s, len(items), sess("a"), items...)
		stored, err := s.After(t.Context(), last, len(items))
		if err != nil || len(stored) != len(items) {
			r.Fatalf("read %d, %v", len(stored), err)
		}
		for i, got := range stored {
			same(r, got, items[i])
			last = got.ID
		}
	})
}

// TestPresenceIsKept tells a field set to nothing from one not set.
//
//	tests: Store.Put, Store.After
//	behaviour: keeps a field set to nothing apart from one unset
//	ft:id=karl.store.proto.presence_is_kept
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestPresenceIsKept(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	empty, zero := "", int64(0)
	bare := &vulturev1.Cite{}
	noSession := &vulturev1.Cite{}
	noSession.SetLine(4)
	turns := []*vulturev1.Turn{
		vulturev1.Turn_builder{}.Build(),
		vulturev1.Turn_builder{Model: &empty, Bytes: &zero}.Build(),
		vulturev1.Turn_builder{Cite: bare}.Build(),
		vulturev1.Turn_builder{Cite: noSession, Texts: []string{""}}.Build(),
	}
	var items []stream.Item
	for i, turn := range turns {
		event := vulturev1.Event_builder{Turn: turn}.Build()
		items = append(items, eventAt(fmt.Sprint("p", i), i+1, event))
	}
	put(t, s, len(items), sess("a"), items...)
	for i, got := range all(t, s) {
		if !proto.Equal(got.Event, items[i].Event) {
			t.Errorf("turn %d came back as %v", i, got.Event)
		}
	}
}
