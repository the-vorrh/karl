// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"pgregory.net/rapid"
)

// made is calls and records as a follower would give them, with no store.
type made struct {
	events []store.Stored
}

// add puts an event into a session that started in cwd.
func (m *made) add(session, cwd string, e *vulturev1.Event) {
	n := len(m.events) + 1
	about := &vulturev1.Session{}
	about.SetCwd(cwd)
	m.events = append(m.events, store.Stored{ID: int64(n), Event: e,
		Ref: fmt.Sprintf("%032x", n), Time: base.Add(time.Duration(n)),
		Held: []store.Held{{Position: int64(n),
			Session: stream.Session{Key: session, About: about}}}})
}

// index takes what was made, as Follow would.
func (m *made) index() *Recall {
	r := &Recall{cur: newState(0), turns: make(chan struct{}, walkers)}
	r.add(r.cur, m.events)
	return r
}

// moved is a record that says where a session is.
func moved(cwd string) *vulturev1.Event {
	return vulturev1.Event_builder{Record: vulturev1.Record_builder{
		Cwd: &cwd}.Build()}.Build()
}

// uses looks a path up as a question would.
func (r *Recall) uses(asked string) looked {
	rest, _ := homed(tidy(asked))
	got, err := r.lookFor(context.Background(),
		wanted{rest, strings.HasPrefix(rest, "/")})
	if err != nil {
		panic(err)
	}
	return got
}

// named sorts the calls that name a path into those that do and may,
// each by the number of its event.
func (r *Recall) named(asked string) (does, placedAt, may []int64) {
	got := r.uses(asked)
	for _, u := range got.sure {
		if does = append(does, u.id); u.how == placed {
			placedAt = append(placedAt, u.id)
		}
	}
	for _, u := range got.unsure {
		may = append(may, u.id)
	}
	return does, placedAt, may
}

// moving is a session that moves about, and another that says nothing of
// where it is.
func moving() *made {
	m := &made{}
	do := func(input string) { m.add("one", "/w/start", call("x", input)) }
	do(`{"file_path":"/w/start/recall/order.go"}`)  // 1
	do(`{"command":"cat recall/order.go"}`)         // 2
	m.add("one", "/w/start", moved("/w/other"))     // 3
	do(`{"command":"cat recall/order.go"}`)         // 4
	do(`{"command":"cd /w/start && cat order.go"}`) // 5
	m.add("one", "/w/start", moved("/w/start/recall"))
	do(`{"command":"gofmt -w order.go"}`)                  // 7
	do(`{"workdir":"/w/start","c":"vi recall/order.go"}`)  // 8
	do(`{"command":"ls ~/start/recall/order.go"}`)         // 9
	do(`{"command":"diff ../recall/order.go order.go.x"}`) // 10
	m.add("two", "", call("x", `{"command":"cat order.go"}`))
	return m
}

// TestPlaced checks which calls name a path, by how it is written and
// where they ran.
//
//	tests: Recall.mentions, state.match, paths.where, state.place
//	behaviour: places what is written in part by the directory, if known
//	ft:id=karl.recall.paths.placed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestPlaced(t *testing.T) {
	t.Parallel()
	r := moving().index()
	for asked, want := range map[string]string{
		"/w/start/recall/order.go": "[1 2 7 8 10] [2 7 8 10] [5 9 11]",
		"recall/order.go":          "[1 2 4 7 8 9 10] [7] [5 11]",
		"order.go":                 "[1 2 4 5 7 8 9 10 11] [] []",
		"./order.go":               "[1 2 4 5 7 8 9 10 11] [] []",
		"/w/other/recall/order.go": "[4] [4] [5 11]",
		"~/recall/order.go":        "[1 2 4 7 8 9 10] [7] [5 11]",
		"other/recall/order.go":    "[4] [4] [5 11]",
		"recall":                   "[] [] []",
		"x/order.go":               "[] [] [5 11]",
		"":                         "[] [] []",
	} {
		does, at, may := r.named(asked)
		if got := fmt.Sprint(does, at, may); got != want {
			t.Errorf("%s: %s", asked, got)
		}
	}
}

// TestPathsSaved checks that what is saved of paths is read back whole.
//
//	tests: paths.encode, decodePaths
//	behaviour: comes back as it was, with what follows it untouched
//	ft:id=karl.recall.paths.saved
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestPathsSaved(t *testing.T) {
	t.Parallel()
	st := moving().index().cur
	was := st.paths
	r := &reader{rest: append(was.encode(nil), "after"...)}
	now := decodePaths(r, len(st.sessions))
	if r.bad || string(r.rest) != "after" || len(now.stays) == 0 ||
		!reflect.DeepEqual(was.stays, now.stays) ||
		!reflect.DeepEqual(was.tools, now.tools) ||
		!reflect.DeepEqual(was.dirs, now.dirs) {
		t.Errorf("%v, %q follows, got %+v", r.bad, r.rest, now)
	}
}

// TestPathsCut cuts and spoils what was saved, which is refused and does
// not panic.
//
//	tests: decodePaths
//	behaviour: refuses what is short or points past its lists
//	anti-test of: TestPathsSaved
//	ft:id=karl.recall.paths.cut
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestPathsCut(t *testing.T) {
	t.Parallel()
	st := moving().index().cur
	whole, sessions := st.paths.encode(nil), len(st.sessions)
	for n := range len(whole) {
		short := &reader{rest: whole[:n]}
		if decodePaths(short, sessions); !short.bad {
			t.Errorf("took the first %d of %d bytes", n, len(whole))
		}
		spoilt := slices.Clone(whole)
		spoilt[n] = 0xff
		decodePaths(&reader{rest: spoilt}, sessions)
	}
}

// files are made paths, with names that begin and end alike.
var files = rapid.Custom(func(t *rapid.T) string {
	part := rapid.SampledFrom([]string{"a", "b", "ab", "x y", "@t"})
	name := rapid.SampledFrom([]string{"c.go", "bc.go", "c.go.bak",
		"Make", "d e.md", ".env"})
	dirs := rapid.SliceOfN(part, 1, 3).Draw(t, "dirs")
	return "/" + strings.Join(append(dirs, name.Draw(t, "name")), "/")
})

// asInput puts a path into a call's input one of the ways harnesses do, and
// says whether the call acts on it: in what another file is written with,
// it is only mentioned. A path with a space must be alone, or quoted.
func asInput(t *rapid.T, p string) (input string, acts bool) {
	forms := []string{
		"file_path", "cat '%s'", "tool --in=\"%s\",x", "see '%s'.",
		"*** Update File: %s\n+y", "`go` \"%s\":12",
	}
	if !strings.Contains(p, " ") {
		forms = append(forms, "cat %s", "x >%s;", "see %s.", "(%s:7)")
	}
	form := rapid.SampledFrom(forms).Draw(t, "form")
	args := map[string]string{"command": fmt.Sprintf(form, p)}
	if form == "file_path" {
		args = map[string]string{"file_path": p}
	}
	if rapid.Bool().Draw(t, "mentioned") {
		args = map[string]string{"file_path": "/kept/n.txt",
			"content": "see '" + p + "' first"}
	}
	b, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return string(b), args["content"] == ""
}

// endings are a path and every shorter one that finds it.
func endings(p string) []string {
	parts := strings.Split(p[1:], "/")
	all := []string{p}
	for i := range parts {
		all = append(all, strings.Join(parts[i:], "/"))
	}
	return all
}

// TestNothingNamedIsMissed makes calls that each name one file, written in
// part or whole, and asks for every file every way. The calls found are
// those made for it, and no others.
//
//	tests: Recall.mentions, spelled
//	behaviour: finds every call naming a path by any ending of it
//	ft:id=karl.recall.paths.nothing_missed
//	ft:role=correctness
//	ft:inputs=property
//	ft:constraints=property;deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestNothingNamedIsMissed(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		m, targets := &made{}, map[int64]string{}
		acts := map[int64]bool{}
		for range rapid.IntRange(1, 6).Draw(t, "calls") {
			file := files.Draw(t, "file")
			parts := strings.Split(file[1:], "/")
			at := rapid.IntRange(0, len(parts)-1).Draw(t, "cwd")
			cwd, as := "/"+strings.Join(parts[:at], "/"), file
			if at > 0 && rapid.Bool().Draw(t, "relative") {
				as = strings.Join(parts[at:], "/")
			}
			m.add("s", "", moved(cwd))
			input, acted := asInput(t, as)
			m.add("s", "", call("x", input))
			id := int64(len(m.events))
			targets[id], acts[id] = file, acted
		}
		r := m.index()
		check(t, r, targets)
		for id, file := range targets {
			for _, u := range r.uses(file).sure {
				if u.id == id && u.acted != acts[id] {
					t.Fatalf("%q: call %d acts %v", file, id, u.acted)
				}
			}
		}
	})
}

// check asks for every ending of every target, and compares.
func check(t *rapid.T, r *Recall, targets map[int64]string) {
	for _, file := range targets {
		for _, asked := range endings(file) {
			var want []int64
			for _, id := range slices.Sorted(maps.Keys(targets)) {
				if slices.Contains(endings(targets[id]), asked) {
					want = append(want, id)
				}
			}
			does, _, _ := r.named(asked)
			if !slices.Equal(does, want) {
				t.Fatalf("%q: got %v, want %v", asked, does, want)
			}
		}
	}
}

// TestBothWays has calls that name one file twice over, once as what they
// act on and once in what they say.
//
//	tests: use.rank, paths.name, state.match
//	behaviour: acting beats mentioning, and either way surely beats may
//	ft:id=karl.recall.paths.both_ways
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestBothWays(t *testing.T) {
	t.Parallel()
	m := &made{}
	// The same path is acted on and mentioned, then two ways of writing
	// it are.
	m.add("s", "", call("x", `{"file_path":"a/x.go","c":"see a/x.go"}`))
	m.add("s", "", call("x",
		`{"file_path":"a/x.go","c":"see /w/a/x.go here"}`))
	r := m.index()
	for asked, want := range map[string]string{
		"a/x.go":    "[1:true 2:true] []",
		"/w/a/x.go": "[2:false] [1:true]",
	} {
		got := r.uses(asked)
		said := func(uses []use) (all []string) {
			for _, u := range uses {
				all = append(all, fmt.Sprintf("%d:%v", u.id, u.acted))
			}
			return all
		}
		if s := fmt.Sprint(said(got.sure), said(got.unsure)); s != want {
			t.Errorf("%s: %s", asked, s)
		}
	}
}
