// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package generate_test

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"pgregory.net/rapid"
)

// golden is the hash of the stream of seed one. A change to it is a change
// to what every Plan makes, and goes with a new version.
//
// It moved with no new version when a question's span gained Said, and
// again when it gained Lookups.
const golden = "a9e4f5ae216ebd99c7acf1b65bfe917f" +
	"1f48094850ad01b81cfef0660855a893"

// TestGolden checks that a Plan still makes what it made.
//
//	tests: New, Made.Sources, Made.Questions
//	behaviour: seed one makes the same bytes it made when this was written
//	ft:id=karl.generate.golden
//	ft:role=regression
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestSeedsDiffer
//	added: 2026-12-22
func TestGolden(t *testing.T) {
	t.Parallel()
	m := generate.New(generate.Plan{Seed: 1})
	sum := sha256.Sum256([]byte(printed(t, m)))
	if got := hex.EncodeToString(sum[:]); got != golden {
		t.Fatalf("the stream of seed one now hashes to %s", got)
	}
}

// failer is what the checks need of a test, fixed or drawn.
type failer interface {
	Fatal(...any)
	Fatalf(string, ...any)
}

// checkAll checks everything a stream holds.
func checkAll(t failer, tb testing.TB, m *generate.Made) {
	all := readAll(tb, m)
	checkBounds(t, m.Plan(), all)
	checkCast(t, m.Plan(), all)
	checkKinds(t, all)
	checkPlaces(t, all)
	checkQuiet(t, m.Plan(), all)
	checkQuestions(t, m, all)
}

// checks is how many plans each property is tried on. The command line's
// -rapid.checks still has the last word.
const checks = "30"

func init() {
	if err := flag.Set("rapid.checks", checks); err != nil {
		panic(err)
	}
}

// sized draws a number for a plan, and half the time none, which takes the
// smallest or the default.
func sized(to int) *rapid.Generator[int] {
	return rapid.OneOf(rapid.Just(0), rapid.IntRange(-1, to))
}

// plans draws plans of many sizes.
func plans() *rapid.Generator[generate.Plan] {
	return rapid.Custom(func(t *rapid.T) generate.Plan {
		p := generate.Plan{
			Seed:     rapid.Uint64().Draw(t, "seed"),
			Names:    rapid.IntRange(-1, 8).Draw(t, "names"),
			Sessions: sized(30).Draw(t, "sessions"),
			Events:   sized(1200).Draw(t, "events"),
		}
		start := rapid.Int64Range(0, 4e9).Draw(t, "from")
		length := rapid.Int64Range(0, 1e8).Draw(t, "length")
		if rapid.Bool().Draw(t, "timed") {
			p.From = time.Unix(start, rapid.Int64Range(0, 1e9-1).
				Draw(t, "nanos"))
			p.To = p.From.Add(time.Duration(length) * time.Second)
		}
		return p
	})
}

// TestSame checks that a Plan gives the same stream twice, from one Made
// read again and from another.
//
//	tests: New, Made.Sources
//	behaviour: one Plan is one stream, however often it is made or read
//	ft:id=karl.generate.same
//	ft:role=property
//	ft:inputs=seeded-rng:rapid
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestSame(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		p := plans().Draw(rt, "plan")
		m := generate.New(p)
		first := printed(t, m)
		if printed(t, m) != first || printed(t, generate.New(p)) != first {
			rt.Fatal("the same plan made two streams")
		}
	})
}

// said is what a stream says and when, and nothing that merely names the
// seed, as its keys and stamps do.
func said(t testing.TB, m *generate.Made) string {
	t.Helper()
	var out strings.Builder
	for _, r := range readAll(t, m) {
		for _, item := range r.items {
			fmt.Fprintln(&out, item.Time, textOf(item.Event))
		}
	}
	return out.String()
}

// TestSeedsDiffer checks that another seed says other things.
//
//	tests: New, Plan.Seed
//	behaviour: two seeds with one Plan otherwise say different things
//	anti-test of: TestSame
//	ft:id=karl.generate.seeds_differ
//	ft:role=property
//	ft:inputs=seeded-rng:rapid
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestSeedsDiffer(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		p := plans().Draw(rt, "plan")
		first := said(t, generate.New(p))
		p.Seed++
		if said(t, generate.New(p)) == first {
			rt.Fatal("two seeds said the same")
		}
	})
}

// TestProperties checks what every stream holds, over many plans.
//
//	tests: New, Made.Sources, Made.Questions, Made.Plan
//	behaviour: every stream has each sort of event and a true answer key
//	ft:id=karl.generate.properties
//	ft:role=property
//	ft:inputs=seeded-rng:rapid
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=census
//	added: 2026-12-22
func TestProperties(t *testing.T) {
	t.Parallel()
	// Half of each session of this one ends on a tool's result, where a
	// fork must not branch.
	checkAll(t, t, generate.New(generate.Plan{Events: 360}))
	rapid.Check(t, func(rt *rapid.T) {
		checkAll(rt, t, generate.New(plans().Draw(rt, "plan")))
	})
}

// TestRoom plans at every size, which must find room for each fact.
//
//	tests: New
//	behaviour: no size of plan leaves a fact without a place
//	ft:id=karl.generate.room
//	ft:role=property
//	ft:inputs=seeded-rng:rapid
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestRoom(t *testing.T) {
	t.Parallel()
	// Plans that have run out of room, which chance seldom finds.
	generate.New(generate.Plan{Seed: 80, Names: 4, Sessions: 40})
	generate.New(generate.Plan{Seed: 154, Sessions: 36})
	rapid.Check(t, func(rt *rapid.T) {
		m := generate.New(generate.Plan{
			Seed:     rapid.Uint64().Draw(rt, "seed"),
			Names:    rapid.IntRange(0, 30).Draw(rt, "names"),
			Sessions: sized(400).Draw(rt, "sessions"),
			Events: rapid.OneOf(rapid.Just(100_000),
				sized(100_000)).Draw(rt, "events"),
		})
		if len(m.Questions()) < 9 {
			rt.Fatal(len(m.Questions()))
		}
	})
}

// checkBounds checks counts, sessions, positions, keys and times.
func checkBounds(t failer, p generate.Plan, all []read) {
	keys := map[string]bool{}
	events := 0
	for _, r := range all {
		if keys[r.session.Key] || r.stamp == "" || r.whole ||
			r.origin == "" {
			t.Fatalf("session %+v", r.session)
		}
		keys[r.session.Key] = true
		checkItems(t, p, r)
		events += len(r.items)
	}
	if len(all) != p.Sessions || events != p.Events {
		t.Fatalf("%d sessions and %d events for %+v",
			len(all), events, p)
	}
	checkKeys(t, all)
}

// checkItems checks the items of one session.
func checkItems(t failer, p generate.Plan, r read) {
	last := p.From
	for i, item := range r.all {
		if item.Position != int64(i)+1 {
			t.Fatalf("position %d at %d", item.Position, i)
		}
		if item.Event.HasName() {
			continue
		}
		if item.Time.Before(last) || !item.Time.Before(p.To) {
			t.Fatalf("time %v after %v in %+v", item.Time, last, p)
		}
		last = item.Time
	}
}

// checkKeys checks that a key names one event, held once by a session.
func checkKeys(t failer, all []read) {
	seen := map[string]stream.Item{}
	for _, r := range all {
		own := map[string]bool{}
		for _, item := range r.all {
			was, ok := seen[item.Key]
			changed := ok && (textOf(was.Event) != textOf(item.Event) ||
				!was.Time.Equal(item.Time) || was.Medium != item.Medium)
			if own[item.Key] || changed {
				t.Fatalf("key %q is used twice", item.Key)
			}
			seen[item.Key], own[item.Key] = item, true
		}
	}
}

// checkCast checks who is in a stream.
func checkCast(t failer, p generate.Plan, all []read) {
	platforms := map[string]map[string]bool{}
	unnamed, renamed, subs := 0, 0, 0
	for _, r := range all {
		switch {
		case r.parent() != "":
			subs++
			checkParent(t, all, r)
		case r.name() == "":
			unnamed++
		default:
			addTo(platforms, r.name(), r.session.Platform)
		}
		if len(r.called) > 1 && r.called[0] != r.name() {
			renamed++
		}
	}
	if len(platforms) != p.Names || unnamed == 0 || renamed == 0 ||
		subs < 2 {
		t.Fatal(len(platforms), unnamed, renamed, subs)
	}
	checkCrossing(t, all, platforms)
	checkTeamAndFork(t, all)
}

// addTo puts a platform into a name's set.
func addTo(to map[string]map[string]bool, name, platform string) {
	if to[name] == nil {
		to[name] = map[string]bool{}
	}
	to[name][platform] = true
}

// checkCrossing checks that each name crosses sessions and platforms.
func checkCrossing(
	t failer, all []read, platforms map[string]map[string]bool,
) {
	for name, on := range platforms {
		sessions := 0
		for _, r := range all {
			if r.name() == name {
				sessions++
			}
		}
		if sessions < 2 || len(on) < 2 {
			t.Fatalf("%s has %d sessions on %v", name, sessions, on)
		}
	}
}

// checkParent checks that a subagent worked while its parent did.
func checkParent(t failer, all []read, sub read) {
	for _, p := range all {
		if p.session.About.GetId() != sub.parent() {
			continue
		}
		first, last := sub.items[0].Time, sub.items[len(sub.items)-1].Time
		if p.session.Platform == sub.session.Platform && p.parent() == "" &&
			!first.Before(p.items[0].Time) &&
			!last.After(p.items[len(p.items)-1].Time) {
			return
		}
	}
	t.Fatalf("subagent %+v has no parent at work", sub.session)
}

// checkTeamAndFork checks for three agents at work at one time, and for a
// session that holds the first events of the one it was forked from.
func checkTeamAndFork(t failer, all []read) {
	begin, end := time.Time{}, time.Unix(1<<50, 0)
	names := map[string]bool{}
	for _, r := range all[:3] {
		names[r.name()] = true
		if first := r.items[0].Time; first.After(begin) {
			begin = first
		}
		if last := r.items[len(r.items)-1].Time; last.Before(end) {
			end = last
		}
	}
	if len(names) != 3 || !begin.Before(end) {
		t.Fatalf("no team: %v from %v to %v", names, begin, end)
	}
	checkFork(t, all)
}

// checkFork finds the fork and compares it with its original.
func checkFork(t failer, all []read) {
	forked := func(r read) bool { return r.session.About.HasForkedFrom() }
	fork := all[slices.IndexFunc(all, forked)]
	of := func(r read) bool {
		return r.session.About.GetId() == fork.session.About.GetForkedFrom()
	}
	from := all[slices.IndexFunc(all, of)]
	if fork.items[0].Key != from.items[0].Key ||
		fork.items[len(fork.items)-1].Key ==
			from.items[len(from.items)-1].Key {
		t.Fatal("the fork does not branch from its original")
	}
}

// checkKinds checks for every kind, and that calls and results match.
func checkKinds(t failer, all []read) {
	kinds := map[stream.Kind]int{}
	mediums := map[string]int{}
	finds := map[vulturev1.FindingKind]int{}
	failed, passed := 0, 0
	for _, r := range all {
		calls := map[string]bool{}
		for _, item := range r.all {
			e := item.Event
			kinds[stream.KindOf(e)]++
			mediums[item.Medium]++
			if e.HasFinding() {
				finds[e.GetFinding().GetKind()]++
			}
			checkOne(t, item, calls)
			if e.HasResult() && e.GetResult().GetError() {
				failed++
			} else if e.HasResult() {
				passed++
			}
		}
	}
	if len(kinds) != 12 || len(finds) != 2 || len(mediums) < 2 ||
		failed == 0 || passed == 0 {
		t.Fatal(kinds, finds, mediums, failed, passed)
	}
}

// checkOne checks what an event of its kind must carry.
func checkOne(t failer, item stream.Item, calls map[string]bool) {
	e, bad := item.Event, false
	switch {
	case e.HasCall():
		call := e.GetCall()
		bad = call.GetId() == "" || call.GetTool() == "" ||
			!strings.HasPrefix(call.GetInput(), "{") || calls[call.GetId()]
		calls[call.GetId()] = true
	case e.HasResult():
		bad = !calls[e.GetResult().GetCallId()] || textOf(e) == ""
	case e.HasTurn():
		bad = textOf(e) == ""
	}
	typed := vulturev1.TurnKind_TURN_KIND_TYPED
	if bad || item.Medium != "" && e.GetTurn().GetKind() != typed {
		t.Fatalf("bad event %v", item)
	}
}

// checkPlaces checks cites, and that records tell of a change of directory.
func checkPlaces(t failer, all []read) {
	for _, r := range all {
		dirs := map[string]bool{}
		for _, item := range r.all {
			e := item.Event
			if e.HasRecord() {
				dirs[e.GetRecord().GetCwd()] = true
			}
			if e.HasTurn() {
				cite := e.GetTurn().GetCite()
				if cite.GetLine() != item.Position ||
					cite.GetSession() != r.session.About.GetId() {
					t.Fatalf("cite %v at %d", cite, item.Position)
				}
			}
		}
		if len(dirs) != 2 && !r.session.About.HasForkedFrom() {
			t.Fatalf("%s was in %v", r.session.Key, dirs)
		}
	}
}

// checkQuiet checks that a fifth of the time has nothing in it.
func checkQuiet(t failer, p generate.Plan, all []read) {
	fifth := p.To.Sub(p.From) / 5
	from := p.From.Add(2 * fifth).Add(time.Second)
	to := p.From.Add(3 * fifth).Add(-time.Second)
	before, after := false, false
	for _, r := range all {
		for _, item := range r.all {
			at := item.Time
			if at.After(from) && at.Before(to) {
				t.Fatalf("%v is in the quiet stretch", at)
			}
			before = before || !at.After(from)
			after = after || !at.Before(to)
		}
	}
	if !before || !after {
		t.Fatal("one side of the quiet stretch is empty")
	}
}
