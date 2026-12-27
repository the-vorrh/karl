// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/store/internal/block"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// number runs a select of one number.
func number(t testing.TB, s *Store, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := s.pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Counts of blocks, of results and of the rest.
const (
	resultBlocks = `SELECT count(*) FROM blocks WHERE results`
	otherBlocks  = `SELECT count(*) FROM blocks WHERE NOT results`
)

// wordy is an item whose words are about as long as asked.
func wordy(key string, position, size int) stream.Item {
	user := vulturev1.Role_ROLE_USER
	text := key + strings.Repeat(" word", size/5)
	return eventAt(key, position, said(text, user, position))
}

// mixed is turns with a result after each, the results much the larger.
func mixed(n int) []stream.Item {
	var items []stream.Item
	for i := range n {
		items = append(items, wordy(fmt.Sprint("turn", i), 2*i+1, 3_000),
			answer(fmt.Sprint("result", i), 2*i+2,
				strings.Repeat("out ", 3_000)))
	}
	return items
}

// layout is each event's ref and where it was laid, in ref order.
func layout(t *testing.T, s *Store) string {
	t.Helper()
	const read = `SELECT string_agg(encode(ref, 'hex') || ' ' || start ||
		' ' || length || ' ' || results, E'\n' ORDER BY ref)
		FROM events JOIN blocks ON blocks.id = block`
	var out string
	if err := s.pool.QueryRow(t.Context(), read).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestSmallPutsPackAsOneLargePut lays the same events in the same places,
// whether they come all at once or a few at a time.
//
//	tests: Store.Put
//	behaviour: lays small puts in blocks as one large put does
//	ft:id=karl.store.blocks.small_puts_pack_as_one_large_put
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestSmallPutsPackAsOneLargePut(t *testing.T) {
	t.Parallel()
	items := mixed(150)
	one, many := open(t, pgtest.Fresh(t)), open(t, pgtest.Fresh(t))
	put(t, one, len(items), sess("a"), items...)
	for i := 0; i < len(items); i += 3 {
		put(t, many, 3, sess("a"), items[i:i+3]...)
	}
	if layout(t, one) != layout(t, many) {
		t.Error("small puts laid the events otherwise")
	}
	for _, sql := range []string{resultBlocks, otherBlocks} {
		a, b := number(t, one, sql), number(t, many, sql)
		if a != b || a < 2 || a > 20 {
			t.Errorf("%s: %d in one put, %d in many", sql, a, b)
		}
	}
	for i, got := range all(t, many) {
		if !proto.Equal(got.Event, cited(items[i].Event, "id-a")) {
			t.Fatalf("event %d came back changed", i)
		}
	}
}

// TestResultsAreApart finds no block holding results beside anything else.
//
//	tests: Store.Put
//	behaviour: keeps results in blocks of their own, within the limit
//	ft:id=karl.store.blocks.results_are_apart
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestResultsAreApart(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 200, sess("a"), mixed(100)...)
	const wrong = `SELECT count(*) FROM events e JOIN blocks b
		ON b.id = e.block WHERE b.results <> (e.kind = $1)`
	if n := number(t, s, wrong, int(stream.Result)); n != 0 {
		t.Errorf("%d events are in a block of the other sort", n)
	}
	over := `SELECT count(*) FROM blocks WHERE size > $1`
	if n := number(t, s, over, block.Limit); n != 0 {
		t.Errorf("%d blocks are over the limit", n)
	}
}

// unpacked runs a read and says how many blocks it unpacked.
func unpacked(s *Store, read func()) int {
	before := s.blocksRead.Load()
	read()
	return int(s.blocksRead.Load() - before)
}

// TestReadingUnpacksEachBlockOnce counts blocks: all of them once for every
// event, and no block of results for a reader that did not ask for them.
//
//	tests: Store.After, Store.Span
//	behaviour: unpacks each wanted block once and no other
//	ft:id=karl.store.blocks.reading_unpacks_each_block_once
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestReadingUnpacksEachBlockOnce(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 200, sess("a"), mixed(100)...)
	others, results := number(t, s, otherBlocks), number(t, s, resultBlocks)
	if others < 2 || results < 2 {
		t.Fatalf("too few blocks to tell: %d and %d", others, results)
	}
	// Each of the reads below is one answer.
	s.after = 1 << 30
	typed := stream.Turn(vulturev1.TurnKind_TURN_KIND_TYPED)
	cases := map[string]struct {
		want int
		read func()
	}{
		"all": {others + results, func() { all(t, s) }},
		"after turns": {others, func() {
			_, _ = s.After(t.Context(), 0, 1000, typed, stream.Call)
		}},
		"after results": {results, func() {
			_, _ = s.After(t.Context(), 0, 1000, stream.Result)
		}},
		"a span of turns": {others, func() {
			spanned(t, s, stream.Span{Kinds: []stream.Kind{typed}})
		}},
	}
	for what, c := range cases {
		if got := unpacked(s, c.read); got != c.want {
			t.Errorf("%s unpacked %d blocks, want %d", what, got, c.want)
		}
	}
}

// TestALargeEvent keeps one of several megabytes, in a block to itself.
//
//	tests: Store.Put, Store.After
//	behaviour: keeps a large event whole in a block to itself
//	anti-test of: TestSmallPutsPackAsOneLargePut
//	ft:id=karl.store.blocks.a_large_event
//	ft:role=correctness
//	ft:inputs=crypto-rand
//	ft:constraints=random-bytes;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestALargeEvent(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	noise := make([]byte, 4<<20)
	_, _ = rand.Read(noise)
	big := answer("big", 2, fmt.Sprintf("%x", noise))
	put(t, s, 3, sess("a"), answer("small", 1, "a"), big,
		answer("after", 3, "b"))
	// All three in one answer.
	s.after = 1 << 30
	got := all(t, s)
	if !proto.Equal(got[1].Event, cited(big.Event, "id-a")) {
		t.Fatal("a large event came back changed")
	}
	const alone = `SELECT count(*) FROM events WHERE block =
		(SELECT block FROM events WHERE id = $1)`
	if n := number(t, s, alone, got[1].ID); n != 1 {
		t.Errorf("the large event shares its block with %d", n-1)
	}
	if n := number(t, s, resultBlocks); n != 3 {
		t.Errorf("%d blocks for two small events around a large one", n)
	}
}

// damaged is ways to spoil the block of the one event stored.
var damaged = map[string]string{
	"a flipped byte": `UPDATE blocks SET data = set_byte(data,
		length(data) / 2, get_byte(data, length(data) / 2) # 16)`,
	"a flipped checksum": `UPDATE blocks SET data = set_byte(data,
		length(data) - 1, get_byte(data, length(data) - 1) # 1)`,
	"a short frame": `UPDATE blocks SET
		data = substring(data from 1 for length(data) - 5)`,
	"a wrong size":    `UPDATE blocks SET size = size + 1`,
	"a wrong place":   `UPDATE events SET start = 1000000`,
	"no block at all": `DELETE FROM blocks`,
}

// TestDamageNamesTheEvent spoils a block in several ways. Reading it is an
// error that says which event and that it is damage, never an empty or a
// wrong answer.
//
//	tests: Store.After
//	behaviour: names the damaged event however a block is spoiled
//	ft:id=karl.store.blocks.damage_names_the_event
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestDamageNamesTheEvent(t *testing.T) {
	t.Parallel()
	for what, spoil := range damaged {
		url := pgtest.Fresh(t)
		s := open(t, url)
		put(t, s, 1, sess("a"), wordy("x", 1, 4_000))
		ref := all(t, s)[0].Ref
		pgtest.Execute(t, url, spoil)
		got, err := s.After(t.Context(), 0, 9)
		if !errors.Is(err, ErrDamaged) || len(got) > 0 {
			t.Errorf("%s gave %v, %v", what, got, err)
			continue
		}
		if !strings.Contains(err.Error(), ref) {
			t.Errorf("%s does not name the event: %v", what, err)
		}
	}
}

// TestBytesThatAreNoEventAreDamage puts a well made block of nonsense in
// place of the one stored, then gives the event again.
//
//	tests: Store.After, Store.Replace
//	behaviour: calls bytes that are no event damage, and a replace mends them
//	ft:id=karl.store.blocks.bytes_that_are_no_event_are_damage
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestBytesThatAreNoEventAreDamage(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 1, sess("a"), item("x", 1))
	size := number(t, s, `SELECT size FROM blocks`)
	var b block.Block
	b.Add(bytes.Repeat([]byte{0xff}, size))
	_, err := s.pool.Exec(t.Context(), `UPDATE blocks SET data = $1`, b.Frame())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.After(t.Context(), 0, 9); !errors.Is(err, ErrDamaged) {
		t.Fatalf("got %v", err)
	}
	replace(t, s, sess("a"), item("x", 1))
	keys(t, all(t, s), "x")
}

// TestASessionThatCannotBeRead spoils what is kept about one of the two
// sessions that hold an event.
//
//	tests: Store.Get, Store.Put
//	behaviour: names each event of an unreadable session once, and the rest
//	ft:id=karl.store.blocks.a_session_that_cannot_be_read
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestASessionThatCannotBeRead(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	s := open(t, url)
	put(t, s, 2, sess("a"), item("x", 1), item("y", 2))
	put(t, s, 0, sess("b"), item("x", 1))
	stored := all(t, s)
	id := stored[0].ID
	pgtest.Execute(t, url, `UPDATE sessions SET about = '\xff'
		WHERE key = 'b'`)
	got, err := s.Get(t.Context(), []int64{id, stored[1].ID, id})
	var damage *Damage
	if !errors.As(err, &damage) || !slices.Equal(damage.IDs, []int64{id}) {
		t.Fatalf("got %v", err)
	}
	keys(t, got, "y")
	_, err = s.Put(t.Context(), sess("b"), lines("y", 1))
	if err == nil {
		t.Error("wrote over what it could not read")
	}
}

// TestAFailingDatabaseIsNotDamage tells the two apart.
//
//	tests: Store.After
//	behaviour: does not call a failing database damage
//	anti-test of: TestDamageNamesTheEvent
//	ft:id=karl.store.blocks.a_failing_database_is_not_damage
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestAFailingDatabaseIsNotDamage(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	s := open(t, url)
	put(t, s, 1, sess("a"), item("x", 1))
	pgtest.Execute(t, url, `DROP TABLE blocks`)
	_, err := s.After(t.Context(), 0, 9)
	if err == nil || errors.Is(err, ErrDamaged) {
		t.Fatalf("got %v", err)
	}
}

// spoiled is a store whose one block of turns, holding x, will not unpack.
func spoiled(t *testing.T) (*Store, int64) {
	url := pgtest.Fresh(t)
	s := open(t, url)
	put(t, s, 1, sess("a"), wordy("x", 1, 4_000))
	id := all(t, s)[0].ID
	pgtest.Execute(t, url, damaged["a flipped checksum"])
	return s, id
}

// TestWritingGoesOnPastDamage begins a new block, leaves the damaged one as
// it was, and reads what is new.
//
//	tests: Store.Put
//	behaviour: writes a new block and leaves the damaged one alone
//	ft:id=karl.store.blocks.writing_goes_on_past_damage
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestWritingGoesOnPastDamage(t *testing.T) {
	t.Parallel()
	s, id := spoiled(t)
	const bytesOf = `SELECT sum(get_byte(data, length(data) - 1))::int
		FROM blocks WHERE id = (SELECT min(id) FROM blocks)`
	before := number(t, s, bytesOf)
	put(t, s, 2, sess("a"), item("y", 2), item("z", 3))
	put(t, s, 1, sess("a"), item("w", 4))
	if n := number(t, s, otherBlocks); n != 2 {
		t.Errorf("%d blocks", n)
	}
	if number(t, s, bytesOf) != before {
		t.Error("the damaged block was written to")
	}
	got, err := s.After(t.Context(), id, 9)
	if err != nil {
		t.Fatal(err)
	}
	keys(t, got, "y", "z", "w")
	if _, err := s.Get(t.Context(), []int64{id}); !errors.Is(err, ErrDamaged) {
		t.Errorf("the damaged event gave %v", err)
	}
}

// TestReplaceRepairsWhatItAloneHolds stores a damaged event afresh.
//
//	tests: Store.Replace
//	behaviour: stores a damaged event afresh when no other holds it
//	ft:id=karl.store.blocks.replace_repairs_what_it_alone_holds
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestReplaceRepairsWhatItAloneHolds(t *testing.T) {
	t.Parallel()
	s, id := spoiled(t)
	replace(t, s, sess("a"), wordy("x", 1, 4_000), item("y", 2))
	got := all(t, s)
	keys(t, got, "x", "y")
	if got[0].ID <= id || number(t, s, otherBlocks) != 1 {
		t.Errorf("x is still %d", got[0].ID)
	}
}

// TestReplaceLeavesDamageThatIsShared does not change what another session
// holds, and writes the rest.
//
//	tests: Store.Replace
//	behaviour: leaves a damaged event another session holds
//	anti-test of: TestReplaceRepairsWhatItAloneHolds
//	ft:id=karl.store.blocks.replace_leaves_damage_that_is_shared
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestReplaceLeavesDamageThatIsShared(t *testing.T) {
	t.Parallel()
	s, id := spoiled(t)
	put(t, s, 0, sess("b"), wordy("x", 1, 4_000))
	replace(t, s, sess("a"), wordy("x", 1, 4_000), item("y", 2))
	got, err := s.After(t.Context(), id, 9)
	if err != nil {
		t.Fatal(err)
	}
	keys(t, got, "y")
	if _, err := s.Get(t.Context(), []int64{id}); !errors.Is(err, ErrDamaged) {
		t.Errorf("the damaged event gave %v", err)
	}
}

// TestAReadSeesOneMoment stops a reader after it has its rows and before it
// has their blocks, takes both away, and lets it go on. It must still read
// what there was when it began.
//
//	tests: Store.After
//	behaviour: a read takes its rows and its blocks from one moment
//	ft:id=karl.store.blocks.one_moment
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestAReadSeesOneMoment(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 2, sess("a"), lines("x", 2)...)
	holder, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.Background()) }()
	hold(t, holder, `LOCK TABLE blocks IN ACCESS EXCLUSIVE MODE`)
	var read []Stored
	var reader sync.WaitGroup
	reader.Go(func() { read = all(t, s) })
	until(t, func() bool { return waiting(t, s) == 1 })
	hold(t, holder, `DELETE FROM places; DELETE FROM events;
		DELETE FROM blocks; COMMIT`)
	reader.Wait()
	keys(t, read, "x:1", "x:2")
	keys(t, all(t, s))
}

// hold runs a statement in the transaction that is holding a reader.
func hold(t *testing.T, tx pgx.Tx, sql string) {
	t.Helper()
	if _, err := tx.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

// TestEmptyBlocksGo drops a block with no event left, and keeps one that a
// shared event is still in.
//
//	tests: Store.Replace
//	behaviour: drops a block with no event left and keeps a shared one
//	ft:id=karl.store.blocks.empty_blocks_go
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestEmptyBlocksGo(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	items := []stream.Item{wordy("x", 1, 100_000), wordy("y", 2, 100_000),
		wordy("z", 3, 100)}
	put(t, s, 3, sess("a"), items...)
	put(t, s, 0, sess("b"), items[2])
	if n := number(t, s, otherBlocks); n != 2 {
		t.Fatalf("%d blocks to begin with", n)
	}
	replace(t, s, sess("a"))
	if n := number(t, s, otherBlocks); n != 1 {
		t.Errorf("%d blocks are left", n)
	}
	keys(t, all(t, s), "z")
	replace(t, s, sess("b"))
	if n := number(t, s, otherBlocks); n != 0 {
		t.Errorf("%d blocks outlived their events", n)
	}
}

// TestAReadGivesWhatItCan reads two blocks of which one is damaged. What is
// sound comes, with an error that names the rest.
//
//	tests: Store.After, Store.Get
//	behaviour: gives the sound events and names the damaged
//	ft:id=karl.store.blocks.a_read_gives_what_it_can
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestAReadGivesWhatItCan(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	s := open(t, url)
	put(t, s, 3, sess("a"), wordy("x", 1, 100_000), wordy("y", 2, 100_000),
		wordy("z", 3, 100))
	stored := all(t, s)
	pgtest.Execute(t, url, `UPDATE blocks SET size = size + 1
		WHERE id = (SELECT max(id) FROM blocks)`)
	got, err := s.After(t.Context(), 0, 9)
	var damage *Damage
	if !errors.As(err, &damage) || !errors.Is(err, ErrDamaged) {
		t.Fatalf("got %v", err)
	}
	keys(t, got, "x")
	slices.Sort(damage.IDs)
	if !slices.Equal(damage.IDs, []int64{stored[1].ID, stored[2].ID}) {
		t.Errorf("damaged %v", damage.IDs)
	}
	got, err = s.Get(t.Context(), []int64{stored[2].ID, stored[0].ID})
	if !errors.As(err, &damage) || errors.Is(err, ErrNotFound) {
		t.Errorf("get gave %v", err)
	}
	keys(t, got, "x")
}

// TestLatestTalliesWhatItCannotRead counts damaged events with the rest.
//
//	tests: Store.Latest
//	behaviour: tallies damaged events with the rest
//	ft:id=karl.store.blocks.latest_tallies_what_it_cannot_read
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestLatestTalliesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	s, _ := spoiled(t)
	put(t, s, 1, sess("a"), item("y", 2))
	got, tally, err := s.Latest(t.Context(), stream.Span{}, 9)
	if !errors.Is(err, ErrDamaged) {
		t.Fatalf("got %v", err)
	}
	keys(t, got, "y")
	if len(tally.Who) != 1 || tally.Who[0].N != 2 {
		t.Errorf("tally %v", tally)
	}
}
