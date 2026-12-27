// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package stream_test

import (
	"testing"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// TestKindNumbers pins the numbers, which are stored. One that moved would
// change what every row already written is taken to be.
//
//	tests: Turn, Call, Result, Name
//	behaviour: holds each kind to the number stored for it
//	ft:id=karl.stream.kind.numbers
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestKindNumbers(t *testing.T) {
	typed := stream.Turn(vulturev1.TurnKind_TURN_KIND_TYPED)
	summary := stream.Turn(vulturev1.TurnKind_TURN_KIND_SUMMARY)
	for _, c := range []struct {
		kind   stream.Kind
		number int32
	}{
		{stream.Turn(vulturev1.TurnKind_TURN_KIND_UNSPECIFIED), 100},
		{typed, 102}, {summary, 107}, {stream.Call, 200},
		{stream.Result, 300}, {stream.Boundary, 400},
		{stream.Finding, 500}, {stream.Record, 600}, {stream.Name, 700},
		{stream.Refusal, 800}, {stream.Usage, 900},
	} {
		if int32(c.kind) != c.number {
			t.Errorf("kind %d should be %d", c.kind, c.number)
		}
	}
}

// TestKindOf reads the kind from events of several sorts.
//
//	tests: KindOf
//	behaviour: gives a turn its own kind and an empty event none
//	ft:id=karl.stream.kind.kind_of
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestKindOf(t *testing.T) {
	plain := vulturev1.TurnKind_TURN_KIND_PLAIN
	turn := vulturev1.Turn_builder{Kind: &plain}.Build()
	for _, c := range []struct {
		event *vulturev1.Event
		want  stream.Kind
	}{
		{&vulturev1.Event{}, 0},
		{vulturev1.Event_builder{Turn: turn}.Build(), stream.Turn(plain)},
		{vulturev1.Event_builder{Call: &vulturev1.Call{}}.Build(),
			stream.Call},
		{vulturev1.Event_builder{Usage: &vulturev1.Usage{}}.Build(),
			stream.Usage},
	} {
		if got := stream.KindOf(c.event); got != c.want {
			t.Errorf("%v is kind %d, want %d", c.event, got, c.want)
		}
	}
}
