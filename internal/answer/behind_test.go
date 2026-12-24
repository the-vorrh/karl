// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package answer

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/janearc/karl/serve"
	"github.com/janearc/karl/tool"
)

// TestNoRoomThatCanBeMade puts the line on listings at the ceiling: one
// with nothing to shorten, and one whose words are all two bytes long.
//
//	tests: behind, trim
//	behaviour: leaves the line off, or cuts words whole, never over
//	ft:id=karl.internal.answer.no_room
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestNoRoomThatCanBeMade(t *testing.T) {
	t.Parallel()
	as := serve.Currency{Cause: serve.Loading}
	full := strings.Repeat("x", 1190)
	if got := behind(tool.Request{}, full, as); got != full {
		t.Errorf("a listing with no quoted words became %d bytes", len(got))
	}
	for extra := range 2 {
		quoted := strings.Repeat("x", extra) + "«" +
			strings.Repeat("é", 590) + "»"
		got := behind(tool.Request{}, quoted, as)
		if len(got) > listingMost || !utf8.ValidString(got) ||
			!strings.Contains(got, more+"»\nkarl is still") {
			t.Errorf("%d bytes: %q", len(got), got[:40])
		}
	}
}

// TestTrimCutsNoMoreThanItMust shortens quoted words to a room that takes
// all of one and part of another, a byte, and none at all.
//
//	tests: trim, longest
//	behaviour: cuts the longest first and only as far as the room asks, and
//	says when it cannot
//	ft:id=karl.internal.answer.trim.exact
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestTheLineFitsTheCeiling
//	added: 2026-12-23
func TestTrimCutsNoMoreThanItMust(t *testing.T) {
	t.Parallel()
	quoted := func(c string, n int) string {
		return "«" + strings.Repeat(c, n) + "»"
	}
	// A short quotation far along its line, which is not to be cut.
	short := strings.Repeat("p", 90) + quoted("s", 3)
	text := "b " + quoted("x", 100) + "\nc " + quoted("y", 90) + "\n" + short
	room := len(text) - 120
	got, ok := trim(text, room)
	if !ok || len(got) != room || !strings.HasSuffix(got, "\n"+short) ||
		!strings.Contains(got, quoted("x", quoteLeast)[:22]+more) {
		t.Errorf("%d for %d: %q", len(got), room, got)
	}
	one := quoted("z", 40)
	if got, ok := trim(one, len(one)-1); !ok || len(got) >= len(one) {
		t.Error("a byte over was let by", got, ok)
	}
	// Too short to give anything up.
	small := quoted("w", quoteLeast+2)
	if got, ok := trim(small, 0); ok || got != small {
		t.Error("cut what cannot be", got, ok)
	}
}
