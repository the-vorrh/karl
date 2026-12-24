// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"slices"
	"testing"
	"time"
)

// TestWhatHasGoneIsTakenOffEveryCount removes events after they were
// indexed, so that the best of two moments and of a third are not there
// when they are read: one moment is left with nothing, one loses one of its
// nine, and one is stood for by other words.
//
//	tests: gathered.lose, gathered.line, walk.bounds, walk.also
//	behaviour: counts, times and repeats leave out exactly what has gone
//	anti-test of: TestAgainstBruteForce
//	ft:id=karl.recall.gone.counts
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestWhatHasGoneIsTakenOffEveryCount(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	// Nine in one moment, and the newest of all ten hours on.
	for i := range 9 {
		p.hold(at(i), turn("emu"), "one")
	}
	p.hold(at(600), turn("emu"), "one")
	p.hold(at(300), turn("owl owl"), "two")
	p.hold(at(1200), turn("owl pond"), "three")
	p.hold(at(1201), turn("owl owl"), "three")
	r := fresh(t, p)
	p.drop(p.held["one"][8].Key, p.held["one"][9].Key,
		p.held["three"][1].Key)
	check := func(query string, total, moments, matches, repeats, more int,
		first, last time.Time, also ...time.Time) {
		t.Helper()
		a := find(t, r, query, 9)
		if a.Total != total || a.Moments != moments || len(a.Found) != 1 {
			t.Fatalf("%s: %d events in %d moments, %d lines", query,
				a.Total, a.Moments, len(a.Found))
		}
		f := a.Found[0]
		var again []time.Time
		for _, s := range f.Also {
			again = append(again, s.Time)
		}
		if f.Matches != matches || f.Repeats != repeats || f.More != more ||
			!f.First.Equal(first) || !f.Last.Equal(last) ||
			!slices.EqualFunc(again, also, time.Time.Equal) {
			t.Errorf("%s: matches %d repeats %d more %d, %v to %v, also %v",
				query, f.Matches, f.Repeats, f.More, f.First, f.Last, again)
		}
	}
	check("emu", 8, 1, 8, 0, 3, at(0), at(7),
		at(6), at(5), at(4), at(3))
	check("owl", 2, 2, 1, 1, 0, at(1200), at(1200))
}
