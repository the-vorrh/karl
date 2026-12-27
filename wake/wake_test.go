// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package wake_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/karl/wake"
	"github.com/the-vorrh/karl/wake/wakemock"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
)

// clock is so many minutes into a made-up day.
func clock(n int) time.Time {
	return time.Date(2001, 2, 3, 4, n, 0, 0, time.UTC)
}

// turn is what someone said, in a minute.
func turn(n int, role vulturev1.Role, text string) store.Stored {
	kind := vulturev1.TurnKind_TURN_KIND_PLAIN
	if role == vulturev1.Role_ROLE_USER {
		kind = vulturev1.TurnKind_TURN_KIND_TYPED
	}
	return store.Stored{Ref: fmt.Sprintf("%032x", n), Time: clock(n),
		Event: vulturev1.Event_builder{Turn: vulturev1.Turn_builder{
			Role: &role, Kind: &kind, Texts: []string{text},
		}.Build()}.Build()}
}

// quill and ada are the person and the agent.
func quill(n int, text string) store.Stored {
	return turn(n, vulturev1.Role_ROLE_USER, text)
}
func ada(n int, text string) store.Stored {
	return turn(n, vulturev1.Role_ROLE_ASSISTANT, text)
}

// wrote is a call of a tool with an input.
func wrote(tool, input string) store.Stored {
	return store.Stored{Event: vulturev1.Event_builder{
		Call: vulturev1.Call_builder{Tool: &tool, Input: &input}.Build(),
	}.Build()}
}

// here are two sessions of one place, the last heard from first.
func here() []store.Housed {
	return []store.Housed{
		{Key: "k2", Native: "22222222-made", Called: "ada",
			First: clock(1), Last: clock(9)},
		{Key: "k1", Native: "11111111-made", First: clock(0),
			Last: clock(0)},
	}
}

// page asks for a page of a store that holds these, and checks whose
// events were read.
func page(t *testing.T, ask wake.Ask, key string, held ...store.Stored,
) string {
	t.Helper()
	s := wakemock.NewMockStore(gomock.NewController(t))
	s.EXPECT().Housed(gomock.Any(), "-made").Return(here(), nil)
	s.EXPECT().Latest(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, span stream.Span, _ int) (
			[]store.Stored, store.Tally, error) {
			if len(span.Who) != 1 || span.Who[0].Session != key {
				t.Errorf("read %v, want %s", span.Who, key)
			}
			return held, store.Tally{}, nil
		})
	ask.Projects, ask.Zone, ask.Person = []string{"-made"}, time.UTC, "quill"
	got, err := wake.Page(t.Context(), s, ask)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// inOrder checks that each of these is in the text, after the one before.
func inOrder(t *testing.T, text string, want ...string) {
	t.Helper()
	rest := text
	for _, w := range want {
		_, after, found := strings.Cut(rest, w)
		if !found {
			t.Fatalf("no %q in its place in:\n%s", w, text)
		}
		rest = after
	}
}

// TestPageSaysWhereItLeftOff reads a session in which the person had the
// last word, after a compaction.
//
//	tests: Page, page.write, page.call
//	behaviour: gives last words, files, other sessions and what was said
//	ft:id=karl.wake.page.where_it_left_off
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestPageSaysWhereItLeftOff(t *testing.T) {
	t.Parallel()
	got := page(t, wake.Ask{Session: "22222222-made", Same: true}, "k2",
		quill(9, "and\nthe roof?"),
		ada(8, "the walls are up"),
		wrote("Edit", `{"file_path":"/made/wall"}`),
		wrote("NotebookEdit", `{"notebook_path":"/made/book"}`),
		wrote("Write", `{"file_path":"/made/wall"}`),
		wrote("Read", `{"file_path":"/made/read"}`),
		wrote("Write", `not json`), wrote("Write", `{}`),
		ada(3, "starting"), quill(2, "build it"), quill(1, " "))
	inOrder(t, got, "this session, before it was compacted",
		`22222222 "ada", 2001-02-03 04:01 to 2001-02-03 04:09`,
		"your last words, 2001-02-03 04:08 #000000000000",
		"| the walls are up\n", "- /made/wall, 2 times\n",
		"- /made/book\n", "other sessions here: 11111111, last",
		"what quill said", "«build it»", "«and the roof?»",
		"may not be answered")
	for _, not := range []string{"starting", "/made/read", "earlier"} {
		if strings.Contains(got, not) {
			t.Errorf("%q is on the page:\n%s", not, got)
		}
	}
}

// TestPageOfTheSessionBefore wakes in a new session, and in one that karl
// has already read some of.
//
//	tests: Page
//	behaviour: tells of the last session that is not the one waking
//	ft:id=karl.wake.page.the_session_before
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestPageOfTheSessionBefore(t *testing.T) {
	t.Parallel()
	got := page(t, wake.Ask{Session: "new"}, "k2",
		ada(8, "done"), quill(2, "build it"))
	inOrder(t, got, "the last session here: 22222222", "«build it»")
	if strings.Contains(got, "may not be answered") {
		t.Error("an answered session is said to wait")
	}
	got = page(t, wake.Ask{Session: "22222222-made"}, "k1")
	inOrder(t, got, "the last session here: 11111111", "nothing quill said")
	if strings.Contains(got, "other sessions") {
		t.Errorf("the one waking is named as another:\n%s", got)
	}
}

// TestPageKeepsWithinItsRoom has far more of everything than fits.
//
//	tests: page.write, page.asked, page.filed, clip
//	behaviour: stays under what a hook may say, and keeps the newest
//	anti-test of: TestPageSaysWhereItLeftOff
//	ft:id=karl.wake.page.room
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestPageKeepsWithinItsRoom(t *testing.T) {
	t.Parallel()
	held := []store.Stored{ada(59, strings.Repeat("é", 50_000))}
	for n := 58; n > 0; n-- {
		held = append(held,
			quill(n, fmt.Sprint("n", n, strings.Repeat(" word", 500))),
			wrote("Write", fmt.Sprintf(`{"file_path":"/%s/%d"}`,
				strings.Repeat("d", 500), n)))
	}
	got := page(t, wake.Ask{}, "k2", held...)
	if n := len([]rune(got)); n > 9000 || n < 8000 {
		t.Errorf("%d characters", n)
	}
	inOrder(t, got, "… (cut)", "d/58\n", "- and 46 more\n",
		"earlier ones: karl find --of 22222222-made", "«n57 ", "«n58 ")
	if strings.Contains(got, "«n1 ") {
		t.Error("the oldest is there")
	}
}

// TestPageSaysWhyThereIsNone has nothing to tell of, and stores that fail.
//
//	tests: Page
//	behaviour: gives ErrNone, or the store's error, and no page
//	ft:id=karl.wake.page.none
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-24
func TestPageSaysWhyThereIsNone(t *testing.T) {
	t.Parallel()
	bad, some := errors.New("made to fail"), gomock.Any()
	ctl := gomock.NewController(t)
	empty, deaf, mute := wakemock.NewMockStore(ctl),
		wakemock.NewMockStore(ctl), wakemock.NewMockStore(ctl)
	empty.EXPECT().Housed(some, some).Return(here(), nil)
	deaf.EXPECT().Housed(some, some).Return(nil, bad)
	mute.EXPECT().Housed(some, some).Return(here(), nil)
	mute.EXPECT().Latest(some, some, some).
		Return(nil, store.Tally{}, bad)
	for _, c := range []struct {
		s    wake.Store
		ask  wake.Ask
		want error
	}{
		{empty, wake.Ask{Session: "unread", Same: true}, wake.ErrNone},
		{deaf, wake.Ask{}, bad}, {mute, wake.Ask{}, bad},
	} {
		got, err := wake.Page(t.Context(), c.s, c.ask)
		if got != "" || !errors.Is(err, c.want) {
			t.Errorf("%q %v, want %v", got, err, c.want)
		}
	}
}
