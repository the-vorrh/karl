// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package backup_test

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/backup"
	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"pgregory.net/rapid"
)

// TestMain runs the tests beside a Postgres of their own.
//
//	tests: pgtest.Start
//	behaviour: runs the package's tests beside a throwaway Postgres
//	ft:id=karl.backup.restore.main
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;env-gated;postgres
//	ft:objective=none
//	ft:no-antitest=harness
//	added: 2026-12-23
func TestMain(m *testing.M) {
	fewer()
	stop := pgtest.Start()
	code := m.Run()
	stop()
	os.Exit(code)
}

// fewer tries the round trip on a few histories, unless the run says how
// many it wants. Each is a whole database.
func fewer() {
	flag.Parse()
	asked := false
	flag.Visit(func(f *flag.Flag) {
		asked = asked || f.Name == "rapid.checks"
	})
	if !asked {
		_ = flag.Set("rapid.checks", "8")
	}
}

// scope is a test, or one case of a property, which closes what it opened.
type scope interface {
	Helper()
	Fatal(args ...any)
	Fatalf(format string, args ...any)
	Cleanup(func())
}

// opened is a store on a database until the scope ends.
func opened(t scope, url string) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// put stores items, which must work.
func put(
	t scope, s *store.Store, to stream.Session, items ...stream.Item,
) {
	t.Helper()
	if _, err := s.Put(context.Background(), to, items); err != nil {
		t.Fatal(err)
	}
}

// sources are a made history's.
func sources(t testing.TB, plan generate.Plan) []stream.Source {
	t.Helper()
	var all []stream.Source
	for source, err := range generate.New(plan).Sources() {
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, source)
	}
	return all
}

// items are a source's.
func items(t testing.TB, source stream.Source) []stream.Item {
	t.Helper()
	var all []stream.Item
	for item, err := range source.Items {
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, item)
	}
	return all
}

// odd are items of the sorts a made history lacks: one with a field this
// build does not know, one larger than a block, one with no time and one
// that came another way.
func odd(n int) []stream.Item {
	role := vulturev1.Role_ROLE_USER
	turn := func(text string) *vulturev1.Event {
		return vulturev1.Event_builder{Turn: vulturev1.Turn_builder{
			Role: &role, Texts: []string{text}}.Build()}.Build()
	}
	later := turn("from a later vulture")
	later.ProtoReflect().SetUnknown(protoreflect.RawFields(
		[]byte{0xc2, 0xb8, 0x02, 0x02, 'h', 'i'}))
	key := func(what string) string {
		return fmt.Sprintf("odd-%d-%s", n, what)
	}
	at := time.Date(2001, 2, 3, 4, 5, 6, 7000, time.UTC)
	return []stream.Item{
		{Key: key("later"), Time: at, Position: 90001, Event: later},
		{Key: key("large"), Time: at, Position: 90002,
			Event: turn(strings.Repeat("a long one ", 20_000))},
		{Key: key("untimed"), Position: 90003, Event: turn("when")},
		{Key: key("other way"), Time: at, Position: 90004,
			Medium: "vendetta", Event: turn("over the wire")},
	}
}

// history puts a drawn history into a database: made sessions, odd events,
// a fork of one, marks, a session replaced with less, and perhaps a block
// damaged.
func history(t *rapid.T, outer testing.TB, url string) {
	s := opened(t, url)
	plan := generate.Plan{Seed: rapid.Uint64().Draw(t, "seed"),
		Sessions: rapid.IntRange(11, 16).Draw(t, "sessions"),
		Events:   rapid.IntRange(100, 400).Draw(t, "events")}
	all := sources(outer, plan)
	for i, source := range all {
		give := items(outer, source)
		if i < 2 {
			give = append(give, odd(i)...)
		}
		put(outer, s, source.Session, give...)
		if rapid.IntRange(0, 3).Draw(t, "marked") == 0 {
			err := s.SetMark(context.Background(), source.Origin,
				source.Stamp+"\x00 read")
			if err != nil {
				outer.Fatal(err)
			}
		}
	}
	// A fork holds the first events of a session, and more of its own.
	first := items(outer, all[0])
	fork := stream.Session{Key: "made:fork", Platform: "claude",
		About: &vulturev1.Session{}}
	put(outer, s, fork, append(first[:min(len(first), 3)], odd(7)...)...)
	if rapid.Bool().Draw(t, "less") {
		last := items(outer, all[len(all)-1])
		err := s.Replace(context.Background(), all[len(all)-1].Session,
			last[:len(last)/2])
		if err != nil && !errors.Is(err, store.ErrShared) {
			outer.Fatal(err)
		}
	}
	if rapid.Bool().Draw(t, "damaged") {
		pgtest.Execute(outer, url, `UPDATE blocks SET size = size + 1
			WHERE id = (SELECT max(id) FROM blocks)`)
	}
}

// read gives every row of a query, each as text.
func query(t scope, url, sql string) []string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	rows, err := conn.Query(ctx, sql)
	if err != nil {
		t.Fatal(err)
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (
		string, error) {
		v, err := row.Values()
		return fmt.Sprint(v), err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// tables is what a database holds, apart from how it is laid in blocks.
func tables(t scope, url string) map[string][]string {
	t.Helper()
	got := map[string][]string{}
	for name, sql := range map[string]string{
		"sessions": `SELECT * FROM sessions ORDER BY sid`,
		"events": `SELECT id, ref, at, kind, role, medium FROM events
			ORDER BY id`,
		"places": `SELECT * FROM places ORDER BY event, sid`,
		"names":  `SELECT * FROM names ORDER BY sid, event`,
		"marks":  `SELECT * FROM marks ORDER BY source`,
		"counts": `SELECT * FROM counts WHERE n <> 0
			ORDER BY party, day, kind, role`,
	} {
		got[name] = query(t, url, sql)
	}
	return got
}

// answers is what the store says of every event, by id, with the ids it
// could not give.
func answers(t scope, s *store.Store) ([]store.Stored, []int64) {
	t.Helper()
	var all []store.Stored
	var lost []int64
	for last := int64(0); ; {
		got, err := s.After(context.Background(), last, 100)
		var damage *store.Damage
		if errors.As(err, &damage) {
			lost = append(lost, damage.IDs...)
			last = max(last, slices.Max(damage.IDs))
		} else if err != nil {
			t.Fatal(err)
		}
		if len(got) == 0 && damage == nil {
			return all, lost
		}
		if len(got) > 0 {
			all, last = append(all, got...), max(last, got[len(got)-1].ID)
		}
	}
}

// same checks that two databases hold the same karl.
func same(t scope, was, is string) {
	t.Helper()
	old, now := tables(t, was), tables(t, is)
	for name := range old {
		if !slices.Equal(old[name], now[name]) {
			t.Fatalf("%s differ: %d rows and %d", name, len(old[name]),
				len(now[name]))
		}
	}
	a, lost := answers(t, opened(t, was))
	b, still := answers(t, opened(t, is))
	if !slices.Equal(lost, still) || len(a) != len(b) {
		t.Fatal(len(a), len(b), lost, still)
	}
	for i := range a {
		if !proto.Equal(a[i].Event, b[i].Event) ||
			!bytes.Equal(a[i].Event.ProtoReflect().GetUnknown(),
				b[i].Event.ProtoReflect().GetUnknown()) {
			t.Fatal("event", a[i].ID, a[i].Event, b[i].Event)
		}
		x, y := a[i], b[i]
		x.Event, y.Event = nil, nil
		if !reflect.DeepEqual(x, y) && fmt.Sprint(x) != fmt.Sprint(y) {
			t.Fatal("of event", x.ID, x, y)
		}
	}
}

// backedUp is the backup of a database, and what it says is in it.
func backedUp(
	t scope, url string, to ...age.Recipient,
) ([]byte, backup.Counts) {
	t.Helper()
	var out bytes.Buffer
	counts, err := backup.Write(context.Background(), &out,
		opened(t, url), to, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes(), counts
}

// restore puts a backup into a database.
func restore(
	t scope, url string, b []byte, with age.Identity,
) (store.Loaded, error) {
	t.Helper()
	var counts backup.Counts
	return opened(t, url).Load(context.Background(), backup.Rows(
		bytes.NewReader(b), []age.Identity{with}, &counts, nil))
}

// TestARestoredKarlIsTheSame backs a made history up, restores it, and
// holds the two to each other, then stores more in the restored one.
//
//	tests: store.Dump, store.Load, Write, Rows
//	behaviour: a restored karl holds and answers what the backed up one did
//	ft:id=karl.backup.restore.same
//	ft:role=correctness
//	ft:inputs=property
//	ft:constraints=property;postgres
//	ft:objective=none
//	ft:no-antitest=TestNothingIsKeptOfARefusedRestore
//	added: 2026-12-23
func TestARestoredKarlIsTheSame(t *testing.T) {
	to, with := key(t)
	rapid.Check(t, func(rt *rapid.T) {
		was, is := pgtest.Fresh(t), pgtest.Fresh(t)
		history(rt, t, was)
		var keys []age.Recipient
		if rapid.Bool().Draw(rt, "encrypted") {
			keys = []age.Recipient{to}
		}
		whole, said := backedUp(rt, was, keys...)
		got, err := restore(rt, is, whole, with)
		if err != nil || got != store.Loaded(said) {
			rt.Fatal(err, got, said)
		}
		same(rt, was, is)
		after := opened(rt, is)
		put(rt, after, sess("made:new"), odd(99)...)
		if a, _ := answers(rt, after); len(a) == 0 ||
			a[len(a)-1].Held[0].Session.Key != "made:new" {
			rt.Fatal("nothing was stored after the restore")
		}
	})
}

// sess is a session of a key.
func sess(key string) stream.Session {
	return stream.Session{Key: key, Platform: "claude",
		About: &vulturev1.Session{}}
}

// TestNothingIsKeptOfARefusedRestore restores cut backups, one of a key not
// given, and into a database that holds something.
//
//	tests: store.Load, Rows
//	behaviour: a restore that fails leaves the database as it was
//	ft:id=karl.backup.restore.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestARestoredKarlIsTheSame
//	added: 2026-12-23
func TestNothingIsKeptOfARefusedRestore(t *testing.T) {
	t.Parallel()
	to, with := key(t)
	was, is := pgtest.Fresh(t), pgtest.Fresh(t)
	s := opened(t, was)
	for _, source := range sources(t, generate.Plan{Seed: 3, Sessions: 11,
		Events: 6000}) {
		put(t, s, source.Session, items(t, source)...)
	}
	whole, _ := backedUp(t, was, to)
	plain, _ := backedUp(t, was)
	_, other := key(t)
	opened(t, is)
	empty := tables(t, is)
	for what, try := range map[string]func() (store.Loaded, error){
		"cut": func() (store.Loaded, error) {
			return restore(t, is, whole[:len(whole)-40], with)
		},
		"another key": func() (store.Loaded, error) {
			return restore(t, is, whole, other)
		},
		"cut, not encrypted": func() (store.Loaded, error) {
			return restore(t, is, plain[:len(plain)-40], with)
		},
	} {
		got, err := try()
		if err == nil || got != (store.Loaded{}) {
			t.Fatal(what, "restored:", got, err)
		}
		for name, rows := range tables(t, is) {
			if len(rows) != len(empty[name]) {
				t.Error(what, "left", len(rows), name)
			}
		}
	}
	if _, err := restore(t, was, whole, with); !errors.Is(err,
		store.ErrNotEmpty) {
		t.Error("restored over a karl:", err)
	}
}
