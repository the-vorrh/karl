// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package collect

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"github.com/the-vorrh/vulture/cite"
	"google.golang.org/protobuf/proto"
)

// message is one made up message of a made up conversation.
type message struct {
	at    time.Time
	role  vulturev1.Role
	words string
}

// awkward are words that a reader could be tempted to tidy.
var awkward = []string{
	"plain", "", "two\n\nparagraphs", "  indented\ttabbed  ",
	"### Explanation\n\n```\ncode\n```", "nul \x00 and return \r",
	"\nblank line each side\n", "漢字 and 👩‍👩‍👧",
	// Just over the size of a block in the store.
	strings.Repeat("long ", 27_000),
}

// madeUp is an id shaped like a uuid, so that a cite can shorten it. It is
// built here so that no uuid is written down.
func madeUp(n int) string {
	zeros := strings.Repeat("0", 11)
	return fmt.Sprintf("%d%s-%s-4%s-8%s-%s0", n+1, zeros[:7],
		zeros[:4], zeros[:3], zeros[:3], zeros)
}

// talk makes three conversations whose messages interleave in time, keyed
// by their ids.
func talk() map[string][]message {
	made := map[string][]message{}
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 3 * len(awkward) {
		id := madeUp(i % 3)
		role := vulturev1.Role_ROLE_USER
		if i%2 == 1 {
			role = vulturev1.Role_ROLE_ASSISTANT
		}
		made[id] = append(made[id], message{
			start.Add(time.Duration(i) * time.Hour), role,
			awkward[(i/3+i)%len(awkward)],
		})
	}
	return made
}

// filed writes each conversation to a file of a new directory.
func filed(t *testing.T, made map[string][]message) string {
	t.Helper()
	dir, number := t.TempDir(), 0
	speakers := map[vulturev1.Role]string{
		vulturev1.Role_ROLE_USER:      "OPERATOR",
		vulturev1.Role_ROLE_ASSISTANT: "assistant",
	}
	for id, all := range made {
		number++
		text := "<!-- window 1 (made up): ChatGPT conversation " + id +
			", made up. -->\n\n# A made-up title\n\n"
		for _, m := range all {
			text += "### " + m.at.Format("2006-01-02T15:04:05") + "  " +
				speakers[m.role] + "\n\n" + m.words + "\n\n"
		}
		name := fmt.Sprintf("%02d-window.md", number)
		err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// given drains the turns of the sources, by conversation id.
func given(
	t *testing.T, sources []stream.Source,
) map[string][]*vulturev1.Event {
	t.Helper()
	events := map[string][]*vulturev1.Event{}
	for _, s := range sources {
		for item, err := range s.Items {
			if err != nil {
				t.Fatal(err)
			}
			if item.Event.HasTurn() {
				id := s.Session.About.GetId()
				events[id] = append(events[id], item.Event)
			}
		}
	}
	return events
}

// kept reads the turns of one session back from the store, in order.
func kept(t *testing.T, s *store.Store, id string) []store.Stored {
	t.Helper()
	who := []stream.Who{{Session: "chatgpt:" + id}}
	got, err := s.Span(context.Background(), stream.Span{Who: who}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(got, func(e store.Stored) bool {
		return !e.Event.HasTurn()
	})
}

// faithful checks one stored turn against the message and the event given.
func faithful(t *testing.T, got store.Stored, m message, e *vulturev1.Event) {
	t.Helper()
	turn := got.Event.GetTurn()
	kind := vulturev1.TurnKind_TURN_KIND_PLAIN
	if m.role == vulturev1.Role_ROLE_USER {
		kind = vulturev1.TurnKind_TURN_KIND_TYPED
	}
	if !proto.Equal(got.Event, e) || turn.GetRole() != m.role ||
		turn.GetKind() != kind || !got.Time.Equal(m.at) ||
		!slices.Equal(turn.GetTexts(), []string{m.words}) {
		t.Fatalf("got %.200v, want %.200q", got.Event, m.words)
	}
}

// spoken is one store holding the made up conversations of talk, and one
// more under another agent's name, for the tests that only read it.
var spoken struct {
	sync.Once
	store  *store.Store
	made   map[string][]message
	events map[string][]*vulturev1.Event
}

// another is the words of the other agent's one message.
const another = "another agent's words"

// heard fills the shared store, once.
func heard(t *testing.T) *store.Store {
	t.Helper()
	spoken.Do(func() {
		s, made := opened(t), talk()
		read := sources(t, filed(t, made), "made-up")
		events := given(t, read)
		ran(t, s, [4]int{3, 0, 3, 0}, read...)
		other := map[string][]message{madeUp(7): {{
			time.Date(2020, 1, 1, 0, 30, 0, 0, time.UTC),
			vulturev1.Role_ROLE_USER, another}}}
		ran(t, s, [4]int{1, 0, 1, 0},
			sources(t, filed(t, other), "other")...)
		spoken.store, spoken.made, spoken.events = s, made, events
	})
	if spoken.made == nil {
		t.Fatal("the shared store could not be filled")
	}
	return spoken.store
}

// TestEveryMessage takes made up conversations through the archive into the
// store, and wants each message back as it was written, once.
//
//	tests: archive.Read, Run, store.Span
//	behaviour: stores every message once, word for word, findable by cite
//	ft:id=karl.collect.archive.every_message
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestWholeUnreadable
//	added: 2026-12-22
func TestEveryMessage(t *testing.T) {
	t.Parallel()
	s := heard(t)
	for id, messages := range spoken.made {
		got, events := kept(t, s, id), spoken.events[id]
		if len(got) != len(messages) || len(events) != len(messages) {
			t.Fatalf("got %d of %d", len(got), len(messages))
		}
		for i, m := range messages {
			faithful(t, got[i], m, events[i])
		}
		cited(t, s, got[0])
	}
	// Each conversation has its name, and the other agent's one message.
	all, err := s.After(context.Background(), 0, 1000)
	if err != nil || len(all) != 3*len(awkward)+3+2 {
		t.Fatalf("got %d events and names, error %v", len(all), err)
	}
}

// cited checks that a turn is found by the cite it carries.
func cited(t *testing.T, s *store.Store, want store.Stored) {
	t.Helper()
	at := want.Event.GetTurn().GetCite()
	ref, err := cite.Parse(fmt.Sprintf("%.8s:%d",
		at.GetSession(), at.GetLine()))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Cited(context.Background(), ref)
	if err != nil || len(got) != 1 || got[0].ID != want.ID {
		t.Fatalf("got %d, error %v", len(got), err)
	}
}

// TestByName finds the agent by its name, and follows it across every
// conversation in the order things were said.
//
//	tests: Run, store.Names, store.Span
//	behaviour: follows a named agent across conversations in time order
//	ft:id=karl.collect.archive.by_name
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestByName(t *testing.T) {
	t.Parallel()
	s := heard(t)
	names, err := s.Names(context.Background())
	if err != nil || len(names) != 2 || names[0].Name != "made-up" ||
		names[0].Sessions != 3 {
		t.Fatalf("got %+v, error %v", names, err)
	}
	var want []message
	for _, all := range spoken.made {

		want = append(want, all...)
	}
	slices.SortFunc(want, func(a, b message) int { return a.at.Compare(b.at) })
	got := streamed(t, s, "made-up")
	if len(got) != len(want) {
		t.Fatalf("followed %d of %d", len(got), len(want))
	}
	for i, m := range want {
		if got[i] != m.words {
			t.Fatalf("turn %d is %.100q", i, got[i])
		}
	}
}

// TestByNameLeavesOthers follows the other agent, and one that is not.
//
//	tests: Run, store.Span
//	behaviour: leaves out of a name's stream what others said
//	anti-test of: TestByName
//	ft:id=karl.collect.archive.by_name_leaves_others
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestByNameLeavesOthers(t *testing.T) {
	t.Parallel()
	s := heard(t)
	got := streamed(t, s, "other")
	if !slices.Equal(got, []string{another}) {
		t.Fatalf("the other agent's stream is %.100q", got)
	}
	if none := streamed(t, s, "nobody"); len(none) != 0 {
		t.Fatalf("nobody's stream is %.100q", none)
	}
}
