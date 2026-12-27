// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// hard are strings that a careless store would refuse or change.
var hard = []string{"", "a\x00b", "\x00", "  kept \r\n\t", `\x41 \\ '`,
	"é é \U0001F600"}

// TestHardStringsAreKept stores hard values in every string the store looks
// at for itself.
//
//	tests: Store.Put, Store.After
//	behaviour: keeps awkward strings byte for byte
//	ft:id=karl.store.store.hard_strings_are_kept
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-by=TestPutRefusesWhatItCannotKeep
//	added: 2026-12-22
func TestHardStringsAreKept(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	for i, v := range hard {
		session := sess(fmt.Sprint(i) + v)
		session.Platform = v
		session.About.SetId(v)
		session.About.SetCwd(v)
		in := item(fmt.Sprint(i)+v, i)
		in.Medium = v
		put(t, s, 2, session, in, named(fmt.Sprint("n", i), 99, v))
		got, err := s.After(t.Context(), 0, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		h := got[len(got)-2].Held[0]
		if got[len(got)-2].Medium != v || h.Session.Key != session.Key ||
			h.Session.Platform != v || h.Name != v ||
			!proto.Equal(h.Session.About, session.About) {
			t.Errorf("value %q came back as %+v", v, h)
		}
	}
}

// TestRefIsTheHashOfTheKey checks what a ref is.
//
//	tests: Store.After
//	behaviour: makes a ref the first half of the key's sha-256
//	ft:id=karl.store.store.ref_is_the_hash_of_the_key
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestRefIsTheHashOfTheKey(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 2, sess("a"), item("x", 1), item("y", 2))
	for i, got := range all(t, s) {
		sum := sha256.Sum256([]byte([]string{"x", "y"}[i]))
		if got.Ref != fmt.Sprintf("%x", sum[:16]) {
			t.Errorf("event %d has ref %s", i, got.Ref)
		}
	}
}

// TestPutAddsOnce counts a key once, within a batch and across batches,
// and leaves what is stored as it was.
//
//	tests: Store.Put
//	behaviour: counts a key once and changes nothing stored
//	ft:id=karl.store.store.put_adds_once
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestPutAddsOnce(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	first, again := item("x", 1), item("x", 9)
	again.Medium = "irc"
	put(t, s, 2, sess("a"), first, again, item("y", 2))
	put(t, s, 1, sess("a"), again, item("z", 3))
	put(t, s, 0, sess("a"), first)
	put(t, s, 0, sess("a"))
	got := all(t, s)
	keys(t, got, "x", "y", "z")
	if got[0].Medium != "" || got[0].Held[0].Position != 1 ||
		got[0].Held[0].Line != 1 {
		t.Errorf("a stored event or place was changed: %+v", got[0])
	}
}

// TestAForkHoldsTheSameEvents gives a fork its own places. The event is
// stored once, and its cite names the first holder's session and line.
//
//	tests: Store.Put
//	behaviour: stores a fork's copy once, cited by its first holder
//	ft:id=karl.store.store.a_fork_holds_the_same_events
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestAForkHoldsTheSameEvents(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 2, sess("a"), lines("x", 2)...)
	copied := item("x:2", 7)
	put(t, s, 0, sess("b"), copied)
	both := all(t, s)
	got := both[1]
	if len(both[0].Held) != 1 || len(got.Held) != 2 || got.Held[0].Session.Key != "a" ||
		got.Held[1].Session.Key != "b" || got.Held[1].Line != 7 ||
		got.Held[1].Position != 7 {
		t.Fatalf("held by %+v", got.Held)
	}
	cite := got.Event.GetTurn().GetCite()
	if cite.GetSession() != "id-a" || cite.GetLine() != 2 {
		t.Fatalf("cited as %v", cite)
	}
}

// TestAboutIsNotForgotten keeps what an earlier reading knew, a parent most
// of all, when a later one lacks it.
//
//	tests: Store.Put
//	behaviour: keeps what an earlier reading knew of a session
//	ft:id=karl.store.store.about_is_not_forgotten
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestAboutIsNotForgotten(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	first := sub("a", "p")
	first.About.SetProject("plan")
	put(t, s, 1, first, item("x", 1))
	later := sess("a")
	later.About.SetParentSession("")
	later.About.SetCwd("somewhere")
	// A field a newer vulture knows, numbered 1000.
	newer := []byte{0xc0, 0x3e, 0x07}
	later.About.ProtoReflect().SetUnknown(newer)
	put(t, s, 0, later)
	about := all(t, s)[0].Held[0].Session.About
	if about.GetParentSession() != "p" || about.GetProject() != "plan" ||
		about.GetCwd() != "somewhere" ||
		!bytes.Equal(about.ProtoReflect().GetUnknown(), newer) {
		t.Fatalf("about is %v", about)
	}
	keys(t, spanned(t, s, stream.Span{}))
}

// TestPutLargeBatch spans several chunks, with a key repeated across two,
// and keeps the batch's order in the ids.
//
//	tests: Store.Put
//	behaviour: keeps a batch's order across chunks
//	ft:id=karl.store.store.put_large_batch
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestPutLargeBatch(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	s.chunk = 4
	batch := lines("x", 3*s.chunk+3)
	batch = append(batch, batch[0])
	put(t, s, len(batch)-1, sess("a"), batch...)
	got := all(t, s)
	for i, g := range got {
		if g.Held[0].Position != int64(i+1) || keyOf(g) != batch[i].Key {
			t.Fatalf("id %d holds %+v", g.ID, g.Held)
		}
	}
	if len(got) != len(batch)-1 {
		t.Fatalf("stored %d events", len(got))
	}
}

// bad are batches that cannot be kept as given.
func bad() map[string][]stream.Item {
	noEvent := item("y", 1)
	noEvent.Event = nil
	broken := item("broken-key", 2)
	broken.Event = said("\xff\xfe", vulturev1.Role_ROLE_USER, 2)
	return map[string][]stream.Item{
		"item 1":     {item("x", 1), item("", 2)},
		"no event":   {item("x", 1), noEvent},
		"broken-key": {item("x", 1), broken},
	}
}

// TestPutRefusesWhatItCannotKeep names the item, and stores nothing.
//
//	tests: Store.Put, Store.Replace
//	behaviour: names what it cannot keep and stores none of it
//	anti-test of: TestPutAddsOnce
//	ft:id=karl.store.store.put_refuses_what_it_cannot_keep
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestPutRefusesWhatItCannotKeep(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	for what, items := range bad() {
		_, err := s.Put(t.Context(), sess("a"), items)
		if err == nil || !strings.Contains(err.Error(), what) {
			t.Errorf("%s gave %v", what, err)
		}
		if err := s.Replace(t.Context(), sess("a"), items); err == nil {
			t.Errorf("%s was replaced", what)
		}
	}
	about := sess("b")
	about.About.SetCwd("\xff")
	for _, session := range []stream.Session{about, sess("")} {
		if _, err := s.Put(t.Context(), session, lines("z", 1)); err == nil {
			t.Errorf("session %q was stored", session.Key)
		}
	}
	keys(t, all(t, s))
	keys(t, spanned(t, s, stream.Span{Who: of("a", "b")}))
}

// TestGet returns events in the order asked, and refuses unknown ids.
//
//	tests: Store.Get
//	behaviour: gives events in the order asked and refuses unknown ids
//	ft:id=karl.store.store.get
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestGet(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 3, sess("a"), lines("x", 3)...)
	ids := all(t, s)
	got, err := s.Get(t.Context(), []int64{ids[2].ID, ids[0].ID, ids[2].ID})
	if err != nil {
		t.Fatal(err)
	}
	keys(t, got, "x:3", "x:1", "x:3")
	if len(got[0].Held) != 1 || got[2].Event.GetTurn() == nil {
		t.Errorf("an id asked twice came back as %+v", got)
	}
	_, err = s.Get(t.Context(), []int64{ids[0].ID, 999, ids[1].ID})
	if !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "999") {
		t.Errorf("unknown id gave %v", err)
	}
	if got, err = s.Get(t.Context(), nil); err != nil || len(got) != 0 {
		t.Errorf("no ids gave %v, %v", got, err)
	}
}

// TestAfter pages through the table by id, by kind when asked.
//
//	tests: Store.After
//	behaviour: pages by id and by kind
//	ft:id=karl.store.store.after
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestAfter(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 4, sub("a", "p"), item("x:1", 1), calls("x:2", 2),
		answer("x:3", 3, "done"), gap("x:4", 4))
	first, err := s.After(t.Context(), 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	keys(t, first, "x:1", "x:2")
	rest, err := s.After(t.Context(), first[1].ID, 9)
	if err != nil {
		t.Fatal(err)
	}
	keys(t, rest, "x:3", "x:4")
	typed := stream.Turn(vulturev1.TurnKind_TURN_KIND_TYPED)
	some, err := s.After(t.Context(), 0, 9, typed, stream.Result)
	if err != nil {
		t.Fatal(err)
	}
	keys(t, some, "x:1", "x:3")
	none, err := s.After(t.Context(), 0, -1)
	if err != nil || len(none) != 0 {
		t.Errorf("a limit below one gave %v, %v", none, err)
	}
}

// mark reads a source's mark and checks it.
func mark(t *testing.T, s *Store, source, want string) {
	t.Helper()
	got, err := s.Mark(t.Context(), source)
	if err != nil || got != want {
		t.Fatalf("mark of %q is %q, %v; want %q", source, got, err, want)
	}
}

// TestMarks keeps one resume point per source, byte for byte.
//
//	tests: Store.Mark, Store.SetMark
//	behaviour: keeps one mark for each source, byte for byte
//	ft:id=karl.store.store.marks
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestMarks(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	s := open(t, url)
	mark(t, s, "a", "")
	for _, value := range []string{"1", "2\x00\xff"} {
		if err := s.SetMark(t.Context(), "a", value); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetMark(t.Context(), "b\x00", "3"); err != nil {
		t.Fatal(err)
	}
	again := open(t, url)
	mark(t, again, "a", "2\x00\xff")
	mark(t, again, "b\x00", "3")
}

// TestOpenAtOnce opens one empty database from several pools together.
//
//	tests: Open
//	behaviour: lets several pools open one empty database at once
//	ft:id=karl.store.store.open_at_once
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=race-safe;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestOpenAtOnce(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	var group sync.WaitGroup
	start := make(chan struct{})
	failed := make([]error, 8)
	stores := make([]*Store, len(failed))
	for i := range failed {
		group.Go(func() {
			<-start
			stores[i], failed[i] = Open(context.Background(), url)
		})
	}
	close(start)
	group.Wait()
	for i, err := range failed {
		if err != nil {
			t.Fatal(err)
		}
		defer stores[i].Close()
	}
	put(t, stores[0], 1, sess("a"), item("x", 1))
	keys(t, all(t, open(t, url)), "x")
}

// TestOpenNewerSchema refuses a database that a later build has changed.
//
//	tests: Open
//	behaviour: refuses a database a later build has changed
//	anti-test of: TestOpenAtOnce
//	ft:id=karl.store.store.open_newer_schema
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestOpenNewerSchema(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	open(t, url)
	pgtest.Execute(t, url, "INSERT INTO schema_version VALUES (99)")
	s, err := Open(context.Background(), url)
	if err == nil {
		s.Close()
		t.Fatal("opened a newer schema")
	}
	if !strings.Contains(err.Error(), "99") {
		t.Fatal(err)
	}
}

// TestGenerationStartsAnywhere keeps a database made again from being taken
// for the one before it, or for a reader that has seen none.
//
//	tests: Open, Store.Generation
//	behaviour: starts each new database at a different generation
//	ft:id=karl.store.store.generation_starts_anywhere
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=random-value;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestGenerationStartsAnywhere(t *testing.T) {
	t.Parallel()
	seen := []int64{0}
	for range 4 {
		url := pgtest.Fresh(t)
		n := generation(t, open(t, url))
		if n <= 0 || n > 1<<62+1 || slices.Contains(seen, n) {
			t.Fatalf("a new database is at generation %d", n)
		}
		seen = append(seen, n)
		if again := generation(t, open(t, url)); again != n {
			t.Fatalf("opened again it moved from %d to %d", n, again)
		}
	}
}

// TestASessionWithNoAbout is stored and read, with no id to cite by.
//
//	tests: Store.Put
//	behaviour: stores and reads a session that says nothing of itself
//	anti-test of: TestAboutIsNotForgotten
//	ft:id=karl.store.store.a_session_with_no_about
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestASessionWithNoAbout(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	bare := stream.Session{Key: "a", Platform: "claude"}
	put(t, s, 1, bare, item("x", 1))
	put(t, s, 0, bare, item("x", 1))
	got := all(t, s)[0]
	cite := got.Event.GetTurn().GetCite()
	if got.Held[0].Session.About == nil || !cite.HasSession() ||
		cite.GetSession() != "" || cite.GetLine() != 1 {
		t.Fatalf("got %+v, cited %v", got.Held[0].Session, cite)
	}
}

// TestOpenRefusesWhatIsNotAURL opens nothing that can be connected to.
//
//	tests: Open
//	behaviour: refuses a url it cannot read
//	ft:id=karl.store.store.open_not_a_url
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestOpenRefusesWhatIsNotAURL(t *testing.T) {
	t.Parallel()
	s, err := Open(t.Context(), "://")
	if err == nil {
		s.Close()
		t.Fatal("opened")
	}
	if !strings.HasPrefix(err.Error(), "store: open: ") {
		t.Errorf("got %v", err)
	}
}

// TestFewConnections reads the settings of a pool from plain and from
// telling urls.
//
//	tests: connect, few
//	behaviour: holds few connections and closes idle ones unless told
//	ft:id=karl.store.connect.few
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestFewConnections(t *testing.T) {
	t.Parallel()
	for url, want := range map[string]struct {
		most int32
		idle time.Duration
	}{
		"postgres:///made-up": {connections, idle},
		"postgres:///made-up?pool_max_conns=9&" +
			"pool_max_conn_idle_time=1h": {9, time.Hour},
	} {
		config, err := pgxpool.ParseConfig(url)
		if err != nil {
			t.Fatal(err)
		}
		few(config, url)
		if config.MaxConns != want.most ||
			config.MaxConnIdleTime != want.idle {
			t.Errorf("%s: %d, %v", url, config.MaxConns,
				config.MaxConnIdleTime)
		}
	}
}
