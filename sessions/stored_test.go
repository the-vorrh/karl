// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"iter"
	"slices"
	"testing"
	"time"

	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// roundTrip are sessions that share no event, one of each harness.
var roundTrip = []string{"claude everything", "claude queued",
	"codex everything", "crush", "opencode", "gemini", "agy"}

// each yields sources as collect takes them.
func each(all []stream.Source) iter.Seq2[stream.Source, error] {
	return func(yield func(stream.Source, error) bool) {
		for _, source := range all {
			if !yield(source, nil) {
				return
			}
		}
	}
}

// collected runs collect over the sources twice and returns what was added
// and what the second run left unread.
func collected(t *testing.T, into *store.Store,
	all []stream.Source) (added, unchanged int) {
	t.Helper()
	ctx := context.Background()
	for range 2 {
		report, err := collect.Run(ctx, into, each(all))
		if err != nil || report.Failed != 0 {
			t.Fatalf("%+v: %v", report.Failures, err)
		}
		added, unchanged = added+report.Added, report.Unchanged
	}
	return added, unchanged
}

// put stores the sessions of roundTrip and returns the store and them.
func put(t *testing.T) (*store.Store, []stream.Source) {
	t.Helper()
	<-serving
	into, err := store.Open(context.Background(), pgtest.Fresh(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(into.Close)
	every := everyRead(t)
	var all []stream.Source
	for _, name := range roundTrip {
		all = append(all, every[name].replayed())
	}

	added, unchanged := collected(t, into, all)
	if unchanged != len(all) || added == 0 {
		t.Errorf("added %d, then left %d unread", added, unchanged)
	}
	return into, all
}

// bare is an event without the session and line of its cite, which a stored
// event takes from whoever held it first.
func bare(of *vulturev1.Event) *vulturev1.Event {
	made, _ := proto.Clone(of).(*vulturev1.Event)
	cite := citeOf(made)
	cite.ClearSession()
	cite.ClearLine()
	return made
}

// held reports whether a stored event is an item, in this session at this
// item's place.
func held(got store.Stored, item stream.Item, key string) bool {
	at := item.Time.Truncate(time.Microsecond)
	if !got.Time.Equal(at) || got.Medium != "" ||
		!proto.Equal(bare(got.Event), bare(item.Event)) {
		return false
	}
	return slices.ContainsFunc(got.Held, func(by store.Held) bool {
		return by.Session.Key == key && by.Position == item.Position &&
			by.Line == citeOf(item.Event).GetLine()
	})
}

// everyStored reads the whole store, by the events' refs.
func everyStored(t *testing.T,
	from *store.Store) map[string]store.Stored {
	t.Helper()
	got, err := from.Span(context.Background(),
		stream.Span{Subs: true}, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	made := map[string]store.Stored{}
	for _, each := range got {
		made[each.Ref] = each
	}
	return made
}

// TestSourcesComeBackFromTheStore collects sessions and reads them back.
//
//	tests: Source, collect.Run, store.Span
//	behaviour: reads back from the store just what each harness gave
//	ft:id=karl.sessions.stored.sources_come_back_from_the_store
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=census
//	added: 2026-12-22
func TestSourcesComeBackFromTheStore(t *testing.T) {
	t.Parallel()
	from, all := put(t)
	stored := everyStored(t, from)
	seen := map[string]bool{}
	for _, source := range all {
		for item, err := range source.Items {
			if err != nil {
				t.Fatal(err)
			}
			ref := refOf(item.Key)
			seen[ref] = true
			if !held(stored[ref], item, source.Session.Key) {
				t.Errorf("%s: item %d is not as put",
					source.Session.Platform, item.Position)
			}
		}
	}
	if len(seen) != len(stored) || len(seen) == 0 {
		t.Errorf("%d items, %d stored", len(seen), len(stored))
	}
}

// refOf is the ref the store gives a key, as docs/store.md says.
func refOf(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:16])
}
