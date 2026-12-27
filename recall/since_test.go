// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// told is the words of some news.
func (n News) told() (got []string) {
	for _, e := range n.Events {
		got = append(got, e.Event.GetTurn().GetTexts()[0])
	}
	return got
}

// TestSince reads on from where a reader got to, in memory and in segments.
//
//	tests: Recall.Since, Recall.after
//	behaviour: gives what matches past an id, in order, and how far it read
//	ft:id=karl.recall.since
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-26
func TestSince(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	path := filepath.Join(t.TempDir(), "index")
	r := opened(t, p.store, path)
	p.in("a", "$km$otter$one", "nothing", "$km$otter$two")
	follow(t, r)
	since := func(r *Recall, after int64, most int) News {
		t.Helper()
		got, err := r.Since(t.Context(), "km", after, stream.Span{},
			most)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := since(r, 0, 9)
	if want := []string{"$km$otter$one", "$km$otter$two"}; !slices.Equal(
		first.told(), want) || first.More {
		t.Fatalf("%q, more %v", first.told(), first.More)
	}
	part := since(r, 0, 1)
	if len(part.Events) != 1 || !part.More ||
		part.Last != part.Events[0].ID {
		t.Errorf("a part: %q, more %v", part.told(), part.More)
	}
	// What was read is written, and the rest comes after it is reopened.
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r = opened(t, p.store, path)
	p.in("b", "$km$otter$three")
	follow(t, r)
	if got := since(r, first.Last, 9).told(); !slices.Equal(got,
		[]string{"$km$otter$three"}) {
		t.Errorf("after the first: %q", got)
	}
	if got := since(r, 0, 9).told(); len(got) != 3 {
		t.Errorf("from the start: %q", got)
	}
}

// TestAntiSince gives nothing twice, and starts again for a store that was.
//
//	tests: Recall.Since, Recall.after
//	behaviour: past the last there is none, and past what there is, all
//	anti-test of: TestSince
//	ft:id=karl.recall.since.none
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-26
func TestAntiSince(t *testing.T) {
	t.Parallel()
	k := real(t)
	says := of(vulturev1.TurnKind_TURN_KIND_PLAIN, "$km$otter$one")
	k.put(t, session("a", ""), line("says", 100, says))
	k.put(t, session("s", "a"), line("sub", 200,
		of(vulturev1.TurnKind_TURN_KIND_PLAIN, "$km$otter$sub")))
	all, err := k.recall.Since(t.Context(), "km", 0, stream.Span{}, 9)
	if err != nil || len(all.Events) != 1 {
		t.Fatalf("%q, %v", all.told(), err)
	}
	for after, want := range map[int64]int{all.Last: 0, all.Last + 99: 1} {
		got, err := k.recall.Since(t.Context(), "km", after,
			stream.Span{}, 9)
		if err != nil || len(got.Events) != want ||
			got.Last != all.Last {
			t.Errorf("after %d: %q to %d, %v", after, got.told(),
				got.Last, err)
		}
	}
}

// TestNameOf says what a session is called.
//
//	tests: Recall.NameOf
//	behaviour: gives a session's name now, or nothing for one not known
//	ft:id=karl.recall.since.name
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-26
func TestNameOf(t *testing.T) {
	t.Parallel()
	k := real(t)
	name := &vulturev1.Name{}
	name.SetKind(vulturev1.NameKind_NAME_KIND_AGENT)
	name.SetText("ada")
	e := &vulturev1.Event{}
	e.SetName(name)
	key := session("a", "").Key
	k.put(t, session("a", ""), line("n", 100, e),
		line("t", 200, turn("otter")))
	if got := k.recall.NameOf(key); got != "ada" {
		t.Errorf("called %q", got)
	}
	if got := k.recall.NameOf("claude:nobody"); got != "" {
		t.Errorf("nobody is called %q", got)
	}
}
