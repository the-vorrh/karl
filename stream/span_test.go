// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package stream_test

import (
	"testing"

	"github.com/the-vorrh/karl/stream"
)

// TestShape checks the word for each number of parties, and that a party
// named twice does not make a quorum.
//
//	tests: Span.Shape
//	behaviour: names a span by how many distinct parties it follows
//	ft:id=karl.stream.span.shape
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestShape(t *testing.T) {
	ada, bo := stream.Who{Name: "ada"}, stream.Who{Session: "bo"}
	for _, c := range []struct {
		who  []stream.Who
		want stream.Shape
	}{
		{nil, stream.Forum},
		{[]stream.Who{ada}, stream.Stream},
		{[]stream.Who{ada, ada}, stream.Stream},
		{[]stream.Who{ada, bo}, stream.Quorum},
	} {
		if got := (stream.Span{Who: c.who}).Shape(); got != c.want {
			t.Errorf("%v is a %s, want %s", c.who, got, c.want)
		}
	}
}
