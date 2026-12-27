// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"context"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// TestMain runs the tests beside a server of their own.
//
//	tests: pgtest.Start
//	behaviour: runs the package's tests beside a throwaway Postgres
//	ft:id=karl.store.helpers.main
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;env-gated;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestMain(m *testing.M) {
	fewer()
	stop := pgtest.Start()
	code := m.Run()
	stop()
	os.Exit(code)
}

// draws is how many cases each property is tried on. Each costs a few
// queries, and the generators are made to need few.
const draws = "20"

// fewer sets rapid to draws, unless the run says how many it wants.
func fewer() {
	flag.Parse()
	asked := false
	flag.Visit(func(f *flag.Flag) { asked = asked || f.Name == "rapid.checks" })
	if !asked {
		_ = flag.Set("rapid.checks", draws)
	}
}

// open opens the database at url until the test ends. Some tests hold
// connections of their own while writers wait, so they are given more
// than karl holds.
func open(t testing.TB, url string) *Store {
	t.Helper()
	if !strings.Contains(url, "pool_max_conns") {
		url += "&pool_max_conns=8"
	}
	s, err := Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// base is a made up moment that the fixtures count from.
var base = time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)

// minute is so many minutes after base.
func minute(n int) time.Time {
	return base.Add(time.Duration(n) * time.Minute)
}

// registry remembers the key behind each ref the fixtures made, since a
// stored event has only the ref.
var registry sync.Map

// keyed notes a key, and gives it back.
func keyed(key string) string {
	registry.Store(hex.EncodeToString(refOf(key)), key)
	return key
}

// sess is a session that no other started.
func sess(key string) stream.Session {
	about := &vulturev1.Session{}
	about.SetId("id-" + key)
	return stream.Session{Key: key, Platform: "claude", About: about}
}

// sub is a subagent of the session with the platform id parent.
func sub(key, parent string) stream.Session {
	s := sess(key)
	s.About.SetParentSession(parent)
	return s
}

// at is a cite of a line, in a session the store will replace.
func at(line int) *vulturev1.Cite {
	c := &vulturev1.Cite{}
	c.SetSession("as read")
	c.SetLine(int64(line))
	return c
}

// said is a typed turn of one role.
func said(text string, role vulturev1.Role, line int) *vulturev1.Event {
	return vulturev1.Event_builder{Turn: vulturev1.Turn_builder{
		Cite: at(line), Role: role.Enum(),
		Kind:  vulturev1.TurnKind_TURN_KIND_TYPED.Enum(),
		Texts: []string{text},
	}.Build()}.Build()
}

// eventAt puts an event at a position, on the line of the same number,
// timed that many minutes after base.
func eventAt(
	key string, position int, event *vulturev1.Event,
) stream.Item {
	return stream.Item{Key: keyed(key), Time: minute(position),
		Position: int64(position), Event: event}
}

// item is what a person said at a position.
func item(key string, position int) stream.Item {
	user := vulturev1.Role_ROLE_USER
	return eventAt(key, position, said("words of "+key, user, position))
}

// lines are the items at positions one to n, keyed by the prefix.
func lines(prefix string, n int) []stream.Item {
	var all []stream.Item
	for i := 1; i <= n; i++ {
		all = append(all, item(fmt.Sprintf("%s:%d", prefix, i), i))
	}
	return all
}

// calls is a tool call at a position.
func calls(key string, position int) stream.Item {
	return eventAt(key, position, vulturev1.Event_builder{
		Call: vulturev1.Call_builder{Cite: at(position),
			Tool: &key}.Build()}.Build())
}

// answer is a tool's result at a position.
func answer(key string, position int, content string) stream.Item {
	return eventAt(key, position, vulturev1.Event_builder{
		Result: vulturev1.Result_builder{Cite: at(position),
			Content: &content}.Build()}.Build())
}

// gap is something that could not be read at a position.
func gap(key string, position int) stream.Item {
	kind := vulturev1.FindingKind_FINDING_KIND_UNREADABLE
	return eventAt(key, position, vulturev1.Event_builder{
		Finding: vulturev1.Finding_builder{Cite: at(position),
			Kind: &kind}.Build()}.Build())
}

// naming is a name of one kind given at a position, with no time.
func naming(
	key string, position int, kind vulturev1.NameKind, text string,
) stream.Item {
	in := eventAt(key, position, vulturev1.Event_builder{
		Name: vulturev1.Name_builder{Cite: at(position),
			Kind: &kind, Text: &text}.Build()}.Build())
	in.Time = time.Time{}
	return in
}

// named is an agent's name given at a position.
func named(key string, position int, text string) stream.Item {
	return naming(key, position, vulturev1.NameKind_NAME_KIND_AGENT, text)
}

// put stores items and checks how many events were new.
func put(
	t testing.TB, s *Store, want int,
	session stream.Session, items ...stream.Item,
) {
	t.Helper()
	added, err := s.Put(t.Context(), session, items)
	if err != nil {
		t.Error(err)
		return
	}
	if added != want {
		t.Errorf("added %d, want %d", added, want)
	}
}

// replace makes a session hold exactly the items.
func replace(
	t testing.TB, s *Store, session stream.Session, items ...stream.Item,
) {
	t.Helper()
	if err := s.Replace(t.Context(), session, items); err != nil {
		t.Error(err)
	}
}

// all reads every stored event in id order.
func all(t testing.TB, s *Store) []Stored {
	t.Helper()
	got, err := s.After(t.Context(), 0, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// spanned reads a whole span.
func spanned(t testing.TB, s *Store, span stream.Span) []Stored {
	t.Helper()
	got, err := s.Span(t.Context(), span, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// keyOf is the key behind a stored event.
func keyOf(s Stored) string {
	key, _ := registry.Load(s.Ref)
	name, _ := key.(string)
	return name
}

// names are the keys of some stored events, in order. Names are events too,
// and are left out, so that tests speak of what was said and done.
func names(got []Stored) []string {
	var have []string
	for _, s := range got {
		if stream.KindOf(s.Event) != stream.Name {
			have = append(have, keyOf(s))
		}
	}
	return have
}

// keys checks which events came back, and in what order.
func keys(t testing.TB, got []Stored, want ...string) {
	t.Helper()
	if have := names(got); !slices.Equal(have, want) {
		t.Errorf("got %q, want %q", have, want)
	}
}

// of asks for sessions by their keys.
func of(sessions ...string) []stream.Who {
	var who []stream.Who
	for _, s := range sessions {
		who = append(who, stream.Who{Session: s})
	}
	return who
}

// called asks for everyone called by a name.
func called(name string) []stream.Who {
	return []stream.Who{{Name: name}}
}

// generation reads the store's generation.
func generation(t testing.TB, s *Store) int64 {
	t.Helper()
	n, err := s.Generation(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return n
}
