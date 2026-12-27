// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/recall/recallmock"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
)

// subs is every time and party, subagents too.
var subs = stream.Span{Subs: true}

// naming asks which calls name a path, which must work.
func naming(
	t testing.TB, r *Recall, path, tool string, span stream.Span,
) Naming {
	t.Helper()
	n, err := r.Naming(
		context.Background(), Asked{Path: path, Tool: tool}, span, 3)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// brief is an answer in a line: the calls by key, with ~ after one that only
// mentions, the counts, and then whatever keeps it from being all there is.
func brief(n Naming) string {
	var calls []string
	for _, s := range n.Calls {
		id := s.Event.GetCall().GetId()
		if s.Mention {
			id += "~"
		}
		calls = append(calls, id)
	}
	counts := func(all []store.Count) string {
		var parts []string
		for _, c := range all {
			parts = append(parts, fmt.Sprintf("%s=%d", c.Value, c.N))
		}
		return strings.Join(parts, ",")
	}
	out := fmt.Sprintf("%v %d [%s] [%s] [%s]", calls, n.Total,
		counts(n.Tools), counts(n.Tally.Who), counts(n.Tally.Months))
	if n.Mentions > 0 {
		out += fmt.Sprintf(" mentions %d", n.Mentions)
	}
	if n.Placed+n.Undated+n.Damaged > 0 || n.Unsure != nil || n.Behind {
		out += fmt.Sprintf(" placed %d unsure [%s] undated %d damaged %d",
			n.Placed, counts(n.Unsure), n.Undated, n.Damaged)
		out += fmt.Sprintf(" behind %v", n.Behind)
	}
	return out
}

// did is a call item some days after base, with its id for its name.
func did(
	id string, position, day int, tool, input string,
) stream.Item {
	at := base.Add(time.Duration(day) * 24 * time.Hour)
	if day < 0 {
		at = time.Time{}
	}
	e := call(tool, input)
	e.GetCall().SetId(id)
	return stream.Item{Key: id, Position: int64(position), Time: at,
		Event: e}
}

// within is a session that started in /w.
func within(key, parent string) stream.Session {
	s := session(key, parent)
	s.About.SetCwd("/w")
	return s
}

// edited is two named sessions and a subagent that all name go.mod, and a
// note that only mentions it.
func edited(t *testing.T) *karl {
	k := real(t)
	edit, read := `{"file_path":"/w/go.mod"}`, `{"path":"/w/go.mod"}`
	k.put(t, within("a", ""), named("ada"),
		did("c1", 1, 1, "Edit", edit), did("c2", 2, 2, "Read", read),
		did("c3", 3, 3, "Bash", `{"command":"cat go.mod"}`),
		did("c4", 4, -1, "Edit", edit),
		did("c5", 5, 4, "Bash", `{"command":"cd x; cat go.mod"}`),
		did("m1", 6, 6, "Write",
			`{"file_path":"/w/notes.md","content":"see go.mod"}`))
	k.put(t, session("b", ""), named("bo"),
		did("c6", 1, 40, "Edit", `{"file_path":"/elsewhere/go.mod"}`))
	k.put(t, within("s", "a"),
		did("c7", 1, 5, "Edit", edit))
	return k
}

// TestNaming checks what is given for a path: the newest, the counts, what
// a tool, a span or a party leaves, and what cannot be placed.
//
//	tests: Recall.Naming, Recall.sure, Recall.unsure, Recall.undated
//	behaviour: every call once, newest first, counted from the index
//	ft:id=karl.recall.naming.naming
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestNaming(t *testing.T) {
	t.Parallel()
	k := edited(t)
	ada := stream.Span{Who: []stream.Who{{Name: "ada"}}}
	early := stream.Span{To: base.Add(84 * time.Hour), Subs: true}
	all := func(path string) Asked {
		return Asked{Path: path, Mentions: true}
	}
	one := func(path, tool string) Asked {
		return Asked{Path: path, Tool: tool}
	}
	for _, c := range []struct {
		asked Asked
		span  stream.Span
		want  string
	}{
		{one("go.mod", ""), subs, "[c6 c7 c5] 7 [Edit=4,Bash=2,Read=1]" +
			" [ada=5,=1,bo=1] [2001-02=5,=1,2001-03=1] mentions 1"},
		{all("go.mod"), subs, "[c6 m1~ c7] 8" +
			" [Edit=4,Bash=2,Read=1,Write=1] [ada=6,=1,bo=1]" +
			" [2001-02=6,=1,2001-03=1] mentions 1"},
		{one("go.mod", "Read"), subs, "[c2] 1 [Edit=4,Bash=2,Read=1]" +
			" [ada=1] [2001-02=1]"},
		{one("go.mod", "Write"), subs, "[] 0 [Edit=4,Bash=2,Read=1]" +
			" [] [] mentions 1"},
		{one("/w/go.mod", ""), subs, "[c7 c3 c2] 5" +
			" [Edit=3,Bash=1,Read=1] [ada=4,=1] [2001-02=4,=1]" +
			" mentions 1 placed 1 unsure [go.mod=1] undated 0" +
			" damaged 0 behind false"},
		{one("/w/go.mod", "Edit"), early, "[c1] 1 [Bash=1,Edit=1,Read=1]" +
			" [ada=1] [2001-02=1] placed 0 unsure []" +
			" undated 1 damaged 0 behind false"},
		{one("go.mod", ""), ada, "[c5 c3 c2] 5 [Bash=2,Edit=2,Read=1]" +
			" [ada=5] [2001-02=4,=1] mentions 1"},
		{one("go.sum", ""), subs, "[] 0 [] [] []"},
		{one("...", ""), subs, "[] 0 [] [] []"},
	} {
		n, err := k.recall.Naming(t.Context(), c.asked, c.span, 3)
		if got := brief(n); err != nil || got != c.want {
			t.Errorf("%+v: %s %v", c.asked, got, err)
		}
	}
	k.recall = opened(t, k.store, k.path)
	got := brief(naming(t, k.recall, "go.mod", "Read", subs))
	if !strings.HasPrefix(got, "[c2] 1 ") {
		t.Errorf("reopened: %s", got)
	}
}

// TestNamingBehind checks that an answer says when the store has moved on:
// by a call not yet followed, or by events taken out.
//
//	tests: Recall.behind
//	behaviour: says so until it has followed again
//	ft:id=karl.recall.naming.behind
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestNaming
//	added: 2026-12-23
func TestNamingBehind(t *testing.T) {
	t.Parallel()
	k := edited(t)
	ctx := context.Background()
	behind := func() bool {
		return naming(t, k.recall, "go.mod", "", subs).Behind
	}
	later := did("c8", 2, 50, "Edit", `{"file_path":"go.mod"}`)
	_, err := k.store.Put(ctx, session("b", ""), []stream.Item{later})
	if err != nil || !behind() {
		t.Error("not behind after a call was stored", err)
	}
	follow(t, k.recall)
	if behind() {
		t.Error("behind after following")
	}
	err = k.store.Replace(ctx, session("b", ""), []stream.Item{later})
	n := naming(t, k.recall, "go.mod", "", subs)
	if err != nil || !n.Behind || n.Total != 7 {
		t.Error("after one was taken out", brief(n), err)
	}
}

// TestNamingDamaged spoils a session before and after it is followed. What
// cannot be read is counted, and left out of the total.
//
//	tests: Recall.calls, Recall.oneByOne
//	behaviour: damage is said, and the rest is still given
//	anti-test of: TestNaming
//	ft:id=karl.recall.naming.damaged
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestNamingDamaged(t *testing.T) {
	t.Parallel()
	k := edited(t)
	spoil := &past{t: t, url: k.url}
	spoil.spoil("b")
	n := naming(t, k.recall, "go.mod", "", subs)
	if got := brief(n); !strings.HasPrefix(got, "[c7 c5 c3] 6 ") ||
		n.Damaged != 1 {
		t.Error("spoilt after following:", got)
	}
	k.recall = opened(t, k.store, k.path+"-new")
	follow(t, k.recall)
	n = naming(t, k.recall, "go.mod", "", subs)
	if n.Total != 6 || n.Damaged == 0 || n.Behind {
		t.Error("spoilt before following:", brief(n))
	}
}

// failing is a store that answers as s does until the n-th use of one of
// its methods.
func failing(
	t *testing.T, s *store.Store, method string, n int,
) *recallmock.MockStore {
	m := recallmock.NewMockStore(gomock.NewController(t))
	used := map[string]int{}
	fail := func(name string) error {
		if used[name]++; name == method && used[name] >= n {
			return errDown
		}
		return nil
	}
	any := gomock.Any()
	m.EXPECT().Generation(any).AnyTimes().DoAndReturn(
		func(ctx context.Context) (int64, error) {
			n, _ := s.Generation(ctx)
			return n, fail("generation")
		})
	m.EXPECT().After(any, any, any, any).AnyTimes().DoAndReturn(
		func(context.Context, int64, int, ...stream.Kind) (
			[]store.Stored, error) {
			return nil, fail("after")
		})
	m.EXPECT().Get(any, any).AnyTimes().DoAndReturn(
		func(ctx context.Context, ids []int64) ([]store.Stored, error) {
			if len(ids) > 1 && method == "one" {
				return nil, store.ErrNotFound
			}
			got, _ := s.Get(ctx, ids)
			return got, errors.Join(fail("get"), fail("one"))
		})
	return m
}

// TestNamingFails checks that a store failing under any read is an error,
// and not a short list.
//
//	tests: Recall.Naming
//	behaviour: every failing read is reported
//	anti-test of: TestNaming
//	ft:id=karl.recall.naming.fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestNamingFails(t *testing.T) {
	t.Parallel()
	k := edited(t)
	early := stream.Span{To: base.Add(156 * time.Hour), Subs: true}
	for _, c := range []struct {
		method, tool string
		n            int
	}{{"generation", "", 1}, {"after", "", 1}, {"get", "", 1},
		{"one", "", 1}} {
		k.recall.store = failing(t, k.store, c.method, c.n)
		_, err := k.recall.Naming(context.Background(),
			Asked{Path: "/w/go.mod", Tool: c.tool}, early, 3)
		if !errors.Is(err, errDown) {
			t.Errorf("%s %d %s: %v", c.method, c.n, c.tool, err)
		}
	}
}

// part reports whether a rune is commonly part of a file's name.
func part(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) ||
		strings.ContainsRune("_-.@+~$%", r)
}

// holds reports whether a value names a path, found the plain way: it is
// there, after a slash or what no name has, and no more of a name follows.
func holds(value, name string) bool {
	for from := 0; ; from++ {
		i := strings.Index(value[from:], name)
		if i < 0 {
			return false
		}
		from += i
		before, _ := utf8.DecodeLastRuneInString(value[:from])
		rest := strings.TrimLeft(value[from+len(name):], "./")
		after, _ := utf8.DecodeRuneInString(rest)
		starts := from == 0 || before == '/' || !part(before)
		if starts && (rest == "" || !part(after)) {
			return true
		}
	}
}

// awkward is a session of calls that name several files each, in the ways a
// shell and a patch do, which the made history does not.
func awkward() stream.Source {
	inputs := []string{
		`{"command":"cat a/one.go b/two.go>c/three.txt"}`,
		`{"command":"sed -n 1,5p 'lib/my.go':3;wc -l a/one.go."}`,
		`{"input":"*** Update File: x/y/z.go\n+see b/two.go"}`,
		`{"command":"grep -r x ./pkg/...&&ls ~/notes/todo.md"}`,
		`{"cmd":["vi","/made/deep/er/a/one.go:12:5","(er/a)"]}`,
		`cut short {"file_path":"/made/cut/one.go`,
		`{"file_path":"/made/notes.md","content":"see go.mod and a/one.go"}`,
		`{"filePath":"x/y/z.go","note":"b/two.go","n":1}`,
		`{"paths":["a/one.go"],"patch":"*** Update File: lib/my.go"}`,
		`{"command":"rm a/one.go","description":"drop b/two.go"}`,
	}
	items := func(yield func(stream.Item, error) bool) {
		for i, input := range inputs {
			id := fmt.Sprintf("awkward-%d", i)
			if !yield(did(id, i+1, i, "Bash", input), nil) {
				return
			}
		}
	}
	return stream.Source{Origin: "awkward", Stamp: "1", Items: items,
		Session: session("awkward", "")}
}

// every is each call a store has, by ref, with its input.
func every(t *testing.T, s *store.Store) map[string]string {
	span := stream.Span{Subs: true, Kinds: []stream.Kind{stream.Call}}
	got, _, err := s.Latest(context.Background(), span, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{}
	for _, c := range got {
		all[c.Ref] = c.Event.GetCall().GetInput()
	}
	return all
}

// decoded is an input's value, or the input itself when it is not JSON.
func decoded(input string) any {
	var v any
	if json.Unmarshal([]byte(input), &v) != nil {
		return input
	}
	return v
}

// subjectKey matches a key that says what a call acts on.
var subjectKey = regexp.MustCompile(
	`((^|[_.-])(file|path)|[a-z](File|Path))([Nn]ame|[Pp]ath)?s?$` +
		`|(^|[_.-])(commands?|cmd|script|shell)$`)

// under are the strings below the keys that match.
func under(v any, keyed bool) (found []string) {
	switch v := v.(type) {
	case string:
		if keyed {
			return []string{v}
		}
	case []any:
		for _, each := range v {
			found = append(found, under(each, keyed)...)
		}
	case map[string]any:
		for key, each := range v {
			found = append(found, under(each, subjectKey.MatchString(key))...)
		}
	}
	return found
}

// actedIn are the strings a call acts on, found the plain way.
func actedIn(input string) []string {
	if keyed := under(decoded(input), false); len(keyed) > 0 {
		return keyed
	}
	var patched []string
	for _, v := range values(nil, decoded(input)) {
		for line := range strings.SplitSeq(v, "\n") {
			if _, name, ok := strings.Cut(line, "*** Update File: "); ok {
				patched = append(patched, name)
			}
		}
	}
	if len(patched) > 0 {
		return patched
	}
	return values(nil, decoded(input))
}

// plainly are the refs of the calls that hold a name, sorted, going by the
// strings each is read for.
func plainly(
	calls map[string]string, name string, read func(string) []string,
) []string {
	var refs []string
	for ref, input := range calls {
		holding := func(v string) bool { return holds(v, name) }
		if slices.ContainsFunc(read(input), holding) {
			refs = append(refs, ref)
		}
	}
	slices.Sort(refs)
	return refs
}

// spoken are all the strings of an input.
func spoken(input string) []string {
	return values(nil, decoded(input))
}

// asks are every file the calls mention, by each of its endings, and some
// that none does.
func asks(calls map[string]string) []string {
	seen := map[string]bool{"go.mod": true, "kite": true, "s.txt": true}
	between := func(r rune) bool { return !part(r) && r != '/' }
	for _, input := range calls {
		for _, v := range spoken(input) {
			for _, word := range strings.FieldsFunc(v, between) {
				word = strings.TrimRight(word, "./")
				for i := strings.Index(word, "/"); i >= 0; {
					seen[word] = true
					word = word[i+1:]
					seen[word] = true
					i = strings.Index(word, "/")
				}
			}
		}
	}
	delete(seen, "")
	return slices.Sorted(maps.Keys(seen))
}

// compared asks for a name and compares what is given with what reading
// every call finds. It gives how many that was.
func compared(
	t *testing.T, r *Recall, calls map[string]string, name string,
) int {
	all, acted := plainly(calls, name, spoken), plainly(calls, name, actedIn)
	only := len(all) - len(acted)
	asks := []struct {
		mentions bool
		want     []string
	}{{false, acted}, {true, all}}
	// With no mentions the two are one question.
	if only == 0 {
		asks = asks[:1]
	}
	for _, c := range asks {
		asked := Asked{Path: name, Mentions: c.mentions}
		n, err := r.Naming(context.Background(), asked, subs, len(calls))
		if err != nil {
			t.Fatal(err)
		}
		var refs []string
		for _, call := range n.Calls {
			refs = append(refs, call.Ref)
		}
		slices.Sort(refs)
		if !slices.Equal(refs, c.want) || n.Total != len(c.want) ||
			n.Mentions != only {
			t.Errorf("%s %v: %d calls, a total of %d and %d mentions,"+
				" want %d and %d", name, c.mentions, len(refs),
				n.Total, n.Mentions, len(c.want), only)
		}
	}
	return len(all)
}

// TestNamingAgainstBruteForce asks for every path in a made history, by
// each ending, and reads every call to see that none is missed, none is
// there that should not be, and mentions are apart.
//
//	tests: Follow, Recall.Naming
//	behaviour: agrees with reading every call
//	ft:id=karl.recall.naming.brute_force
//	ft:role=correctness
//	ft:inputs=made
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestNamingAgainstBruteForce(t *testing.T) {
	t.Parallel()
	k := real(t)
	plan := generate.Plan{Seed: 3, Sessions: 16, Events: 500,
		Also: []stream.Source{awkward()}}
	made := generate.New(plan).Sources()
	got, err := collect.Run(context.Background(), k.store, made)
	if err != nil || got.Failed != 0 {
		t.Fatal(got, err)
	}
	follow(t, k.recall)
	calls := every(t, k.store)
	found := 0
	for _, name := range asks(calls) {
		found += compared(t, k.recall, calls, name)
	}
	if len(calls) < 60 || found < 3*len(calls) {
		t.Errorf("only %d calls, found %d times", len(calls), found)
	}
}

// TestNamingUnheld indexes a call that no session holds, which still names
// its file, and a record, which starts no session.
//
//	tests: state.place
//	behaviour: a call with no holder is found, unplaced
//	ft:id=karl.recall.naming.unheld
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestPlaced
//	added: 2026-12-23
func TestNamingUnheld(t *testing.T) {
	t.Parallel()
	r := &Recall{cur: newState(0), turns: make(chan struct{}, walkers)}
	r.add(r.cur, []store.Stored{
		{ID: 1, Ref: "01", Event: moved("/w")},
		{ID: 2, Ref: "02", Event: call("x", `{"path":"a.go"}`)},
		{ID: 3, Ref: "03", Event: &vulturev1.Event{}},
	})
	does, _, _ := r.named("a.go")
	_, _, may := r.named("/w/a.go")
	if !slices.Equal(does, []int64{2}) || !slices.Equal(may, []int64{2}) {
		t.Errorf("does %v, may %v", does, may)
	}
}

// TestNamingMoved follows a session through the records that say where it
// went, and places what it names by where it was at each call.
//
//	tests: Follow, state.place, Recall.Naming
//	behaviour: a followed record moves the calls after it
//	ft:id=karl.recall.naming.moved
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestPlaced
//	added: 2026-12-23
func TestNamingMoved(t *testing.T) {
	t.Parallel()
	k := real(t)
	cat := `{"command":"cat go.mod"}`
	record := func(position int, cwd string) stream.Item {
		return line(cwd, position, moved(cwd))
	}
	k.put(t, within("a", ""), did("first", 1, 1, "Bash", cat),
		record(2, "/other"), did("second", 3, 2, "Bash", cat),
		record(4, "/w"), did("third", 5, 3, "Bash", cat))
	got := brief(naming(t, k.recall, "/w/go.mod", "", subs))
	if !strings.HasPrefix(got, "[third first] 2 ") {
		t.Error(got)
	}
	k.recall = opened(t, k.store, k.path)
	got = brief(naming(t, k.recall, "/other/go.mod", "", subs))
	if !strings.HasPrefix(got, "[second] 1 ") {
		t.Error("reopened:", got)
	}
}
