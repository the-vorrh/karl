// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/store"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"pgregory.net/rapid"
)

// scraps are what the strings of a made input are put together from.
var scraps = []string{"a.go", "/x/y.md", "my dir/", "the", "see", " ", " ",
	"cd", "x", "-C", "12:5", "..", ".", "/", "//go:build", "é.txt", "東京",
	"\"", "'", "\n", "\r\n", "*** Add File: ", "*** Update File: ",
	"*** Move to: ", "${HOME}", "$HOME", "~", "\\", "\x00", "Makefile",
	"LICENSE", "rm", "--file=", "\t", "<&>", "\u2028", "🦆"}

// madeKeys are the names inputs give their values.
var madeKeys = []string{"file_path", "path", "paths", "Command", "cmd",
	"description", "content", "cwd", "pattern", "file_type", "input",
	"script", "notebookPath", "dir_name", "", "n"}

// quoted is a JSON string of s, or one written as the standard encoder
// would not write it.
func quoted(t *rapid.T, s string) string {
	odd := []string{`"\ud800"`, `"a\u0041\/b.go"`, "\"\xff\xfe a.go\"",
		`"\udc00\ud800x"`, `"\ud83e\udd86.md"`, "\"a\tb\"", `"\q"`,
		"\"\xed\xa0\x80\""}
	if rapid.IntRange(0, 11).Draw(t, "odd") == 0 {
		return rapid.SampledFrom(odd).Draw(t, "string")
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// words is a string made of scraps.
func drawn(t *rapid.T) string {
	return strings.Join(rapid.SliceOfN(rapid.SampledFrom(scraps), 0, 14).
		Draw(t, "scraps"), "")
}

// madeValue is a JSON value, as text.
func madeValue(t *rapid.T, deep int) string {
	kind := rapid.IntRange(0, 9).Draw(t, "kind")
	if deep > 2 && kind < 3 {
		kind = 5
	}
	var all []string
	switch kind {
	case 0, 1:
		for range rapid.IntRange(0, 4).Draw(t, "names") {
			key := rapid.SampledFrom(madeKeys).Draw(t, "key")
			all = append(all, quoted(t, key)+" :"+madeValue(t, deep+1))
		}
		return "{" + strings.Join(all, ",") + "}"
	case 2:
		for range rapid.IntRange(0, 4).Draw(t, "items") {
			all = append(all, madeValue(t, deep+1))
		}
		return "[" + strings.Join(all, ", ") + "]"
	case 3:
		return rapid.SampledFrom([]string{"1", "-0", "1.50", "1e400",
			"-1e999", "1e-999", "12345678901234567890.5", "true", "false",
			"null", "01", "+1", "1.", "nul"}).Draw(t, "bare")
	}
	return quoted(t, drawn(t))
}

// madeInput is a call's input: an object, any value, or one spoilt.
func madeInput(t *rapid.T) string {
	switch rapid.IntRange(0, 9).Draw(t, "input") {
	case 0:
		return drawn(t)
	case 1:
		whole := madeValue(t, 0)
		return whole[:rapid.IntRange(0, len(whole)).Draw(t, "cut")]
	case 2:
		return madeValue(t, 0) + rapid.SampledFrom([]string{" ", "\n",
			" {}", ",", "x", "]", "\ufeff"}).Draw(t, "after")
	case 3:
		return rapid.SampledFrom([]string{" ", "\ufeff", "\n\t"}).
			Draw(t, "before") + madeValue(t, 0)
	case 4:
		return madeValue(t, 0)
	}
	var all []string
	for range rapid.IntRange(0, 5).Draw(t, "arguments") {
		key := rapid.SampledFrom(madeKeys).Draw(t, "key")
		all = append(all, quoted(t, key)+":"+madeValue(t, 1))
	}
	return "{" + strings.Join(all, ",") + "}"
}

// addedAsBefore notes what a call names as it was noted when every name met
// was listed and then sorted out.
func addedAsBefore(p *paths, s store.Stored) {
	call := s.Event.GetCall()
	named := oldSpelled(call.GetInput())
	if len(named.acted)+len(named.said) == 0 {
		return
	}
	c := caller{id: s.ID, tool: p.tools.number(call.GetTool()),
		dir: p.dirs.number(named.dir), moves: named.moves}
	p.held += callerCost
	at := uint32(len(p.callers))
	p.callers = append(p.callers, c)
	acted := map[string]bool{}
	for _, written := range named.said {
		acted[written] = false
	}
	for _, written := range named.acted {
		acted[written] = true
	}
	for _, written := range slices.Sorted(maps.Keys(acted)) {
		n := p.path(written)
		entry := at << 1
		if acted[written] {
			entry |= actedOn
		}
		p.calls[n] = append(p.calls[n], entry)
		p.held += entryCost
	}
}

// resulted is a call's result with this content.
func resulted(content string) *vulturev1.Event {
	b := vulturev1.Result_builder{Content: &content}
	return vulturev1.Event_builder{Result: b.Build()}.Build()
}

// writtenPaths is the bytes of a segment with these calls' paths.
func writtenPaths(t *rapid.T, path string, p *paths) []byte {
	w, err := segment.Create(path, 0, unsynced)
	if err != nil {
		t.Fatal(err)
	}
	p.write(w, func(id int64) (int, bool) { return int(id), true })
	s, err := w.Finish()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Release()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestSpelledAsBefore spells and reads made inputs, sound and spoilt, and
// holds the names, the words and what is stored of them to what the plain
// way of making them gave.
//
//	tests: taken, spelledOf, parsed, joined, words, paths.add
//	behaviour: what is read of a call is what reading it plainly gives
//	ft:id=karl.recall.spell.as_before
//	ft:role=correctness
//	ft:inputs=property
//	ft:constraints=property;temp-files
//	ft:objective=none
//	ft:no-antitest=TestNothingNamedIsMissed
//	added: 2026-12-23
func TestSpelledAsBefore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	rapid.Check(t, func(t *rapid.T) {
		now, was := newPaths(), newPaths()
		for id := range rapid.IntRange(1, 4).Draw(t, "calls") {
			input := madeInput(t)
			e := call(rapid.SampledFrom([]string{"", "Read"}).
				Draw(t, "tool"), input)
			text, names := taken(e)
			old := oldSpelled(input)
			// Of two directories given, either may be taken.
			two := strings.Count(input, `"cwd"`) > 1
			if !slices.Equal(names.names(isActed), once(old.acted)) &&
				len(old.acted)+len(names.names(isActed)) > 0 ||
				!slices.Equal(names.names(isSaid), once(old.said)) &&
					len(old.said)+len(names.names(isSaid)) > 0 ||
				names.moves != old.moves ||
				!two && names.dir != old.dir {
				t.Fatalf("%q spells %v %q %v, was %v %v %q %v", input,
					names.met, names.dir, names.moves, old.acted,
					old.said, old.dir, old.moves)
			}
			result := resulted(input)
			if text != oldIndexed(e) || words(e) != oldWords(e) ||
				words(result) != oldWords(result) {
				t.Fatalf("%q is read %q and %q, was %q and %q", input,
					text, words(e), oldIndexed(e), oldWords(e))
			}
			if !two {
				stored := store.Stored{ID: int64(id), Event: e}
				now.add(stored, names)
				addedAsBefore(was, stored)
			}
		}
		if !reflect.DeepEqual(now, was) || !bytes.Equal(
			writtenPaths(t, filepath.Join(dir, "now"), now),
			writtenPaths(t, filepath.Join(dir, "was"), was)) {
			t.Fatalf("kept %+v, was %+v", now, was)
		}
	})
}

// TestNestedAsBefore reads inputs nested to the decoder's limit and past it,
// where they stop being JSON and are read as they stand.
//
//	tests: taken, parsed, words
//	behaviour: what is nested too deep is read as the plain way reads it
//	anti-test of: TestSpelledAsBefore
//	ft:id=karl.recall.spell.nested
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestNestedAsBefore(t *testing.T) {
	t.Parallel()
	for _, deep := range []int{10_000, 10_001} {
		for open, close := range map[string]string{"[": "]", `{"p":`: "}"} {
			e := call("T", strings.Repeat(open, deep)+`"a.go"`+
				strings.Repeat(close, deep))
			text, names := taken(e)
			acted := once(oldSpelled(written(e)).acted)
			if text != oldIndexed(e) || words(e) != oldWords(e) ||
				!slices.Equal(names.names(isActed), acted) {
				t.Errorf("%d of %s: %v", deep, open, names.met)
			}
		}
	}
}

// TestNothingKeptHoldsALargeInput adds a call with a large input that names
// a few paths, and measures what stays once the call is let go.
//
//	tests: taken, paths.add, numbering.number
//	behaviour: the names kept of a call do not keep its input
//	ft:id=karl.recall.spell.let_go
//	ft:role=performance
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=compactness
//	ft:no-antitest=TestSpelledAsBefore
//	added: 2026-12-23
func TestNothingKeptHoldsALargeInput(t *testing.T) {
	const size = 8 << 20
	live := func() int64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	p := newPaths()
	before := live()
	func() {
		content := strings.Repeat("made/up.go and LICENSE ", size/23)
		e := call("Write", `{"file_path":"/w/big.txt","cwd":"/w/here",`+
			`"content":"`+content+`"}`)
		_, names := taken(e)
		p.add(store.Stored{ID: 1, Event: e}, names)
	}()
	if grew := live() - before; grew > size/4 {
		t.Errorf("%d bytes stay of an input of %d", grew, size)
	}
	if len(p.written.all) != 5 || p.dirs.all[1] != "/w/here" {
		t.Errorf("kept %q and %q", p.written.all, p.dirs.all)
	}
}
