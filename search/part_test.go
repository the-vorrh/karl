// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package search

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/search/segment"
	"pgregory.net/rapid"
)

// spoken are what the documents of parts are made of: the words the oracle
// draws, and compounds of them.
var spoken = append([]string{"ab-cd", "run.task", "ef_gh"}, owned...)

// none gives a document no fields.
func none(int64) []byte { return nil }

// unsynced leaves a file to the system, which a test may.
func unsynced(*os.File) error { return nil }

// flushed writes an index to a segment and reads its words.
func flushed(t *rapid.T, path string, x *Index) *Part {
	w, err := segment.Create(path, 0, unsynced)
	if err != nil {
		t.Fatal(err)
	}
	if err := x.Write(w, none); err != nil {
		t.Fatal(err)
	}
	s, err := w.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return NewPart(s)
}

// split is an index in memory and parts, which between them hold what one
// model index holds.
type split struct {
	model, memory *Index
	parts         []*Part
	next          int64
}

// add puts a random document in the model and in memory.
func (s *split) add(t *rapid.T) {
	s.next += rapid.Int64Range(1, 3).Draw(t, "step")
	text := strings.Join(words(t, "doc", spoken, 12), " ")
	s.model.Add(s.next, strings.ToLower(text))
	s.memory.Add(s.next, strings.ToLower(text))
}

// remove takes a document out of the model and out of wherever it is.
func (s *split) remove(t *rapid.T) {
	id := rapid.Int64Range(0, s.next+1).Draw(t, "gone")
	s.model.Remove(id)
	s.memory.Remove(id)
	for i, p := range s.parts {
		if n, ok := p.Segment().Find(id); ok {
			s.parts[i] = p.Without(n, n)
		}
	}
}

// drawSplit fills the model and the parts with the same documents, flushing
// and removing now and then.
func drawSplit(t *rapid.T, dir string) *split {
	s := &split{model: New(), memory: New()}
	for range rapid.IntRange(0, 60).Draw(t, "steps") {
		switch rapid.IntRange(0, 9).Draw(t, "what") {
		case 0:
			path := filepath.Join(dir, "p"+string(rune('a'+len(s.parts))))
			s.parts = append(s.parts, flushed(t, path, s.memory))
			s.memory = New()
		case 1:
			s.remove(t)
		default:
			s.add(t)
		}
	}
	return s
}

// drawQuery is loose words and perhaps a phrase.
func drawQuery(t *rapid.T) string {
	text := strings.Join(words(t, "loose", spoken, 3), " ")
	if phrase := words(t, "phrase", spoken, 3); len(phrase) > 0 {
		text += ` "` + strings.Join(phrase, " ") + `"`
	}
	return text
}

// TestPartsAsOne splits random documents between memory and segments, and
// holds a search over them to one over an index of them all: the same hits,
// scores, order and words matched.
//
//	tests: Across, Index.Write, Index.Remove, Part.Without
//	behaviour: how documents are split makes no difference to a search
//	anti-test of: TestPartsSpoilt
//	ft:id=karl.search.parts.as-one
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=property
//	ft:objective=none
//	added: 2026-12-23
func TestPartsAsOne(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	rapid.Check(t, func(t *rapid.T) {
		s := drawSplit(t, dir)
		defer func() {
			for _, p := range s.parts {
				p.Segment().Release()
			}
		}()
		for range 8 {
			query := drawQuery(t)
			limit := rapid.IntRange(1, 70).Draw(t, "limit")
			want := s.model.Search(query, limit)
			got, err := Across(s.memory, s.parts, query, limit)
			if err != nil {
				t.Fatal(err)
			}
			for i := range got {
				got[i].Part, got[i].Number = 0, 0
			}
			for i := range want {
				want[i].Part, want[i].Number = 0, 0
			}
			if !reflect.DeepEqual(got, want) && len(got)+len(want) > 0 {
				t.Fatalf("%q\ngot  %v\nwant %v", query, got, want)
			}
		}
	})
}

// placed checks that each hit says where its document is.
func placed(t *testing.T, parts []*Part, hits []Hit) {
	t.Helper()
	for _, h := range hits {
		if h.Part == InMemory {
			continue
		}
		if id := parts[h.Part].Segment().ID(h.Number); id != h.ID {
			t.Fatalf("hit %d is said to be at %d", h.ID, id)
		}
	}
}

// spoilt is a part whose postings name a document it does not have.
func spoilt(t *testing.T) *Part {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s")
	w, err := segment.Create(path, 0, unsynced)
	if err != nil {
		t.Fatal(err)
	}
	w.Doc(1, 1, nil)
	w.Dict(termsName)
	var p postings
	p.add(7, []occurrence{{term: "ab", width: 1}})
	w.Add([]byte("ab"), appendEntry(nil, 1, 7, p.buf))
	w.Add([]byte("cd"), []byte{0x80})
	w.Add([]byte("ef"), []byte{0x01, 0x80})
	// A list that says it has more documents than there are.
	var q postings
	q.add(0, []occurrence{{term: "gh", width: 1}})
	w.Add([]byte("gh"), appendEntry(nil, 99, 0, q.buf))
	// Entries whose counts run past what a number holds.
	over := append(bytes.Repeat([]byte{0xff}, 10), 1)
	w.Add([]byte("gi"), over)
	w.Add([]byte("gj"), append([]byte{1}, over...))
	// An entry of a document that has the term no times.
	w.Add([]byte("gk"), appendEntry(nil, 1, 0, []byte{0, 0}))
	s, err := w.Finish()
	if err != nil {
		t.Fatal(err)
	}
	part := NewPart(s)
	t.Cleanup(s.Release)
	return part
}

// TestPartsSpoilt searches a part that is wrong inside.
//
//	tests: Across, Part.doc
//	behaviour: a list that cannot be true is an error, not a crash
//	anti-test of: TestPartsAsOne
//	ft:id=karl.search.parts.spoilt
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestPartsSpoilt(t *testing.T) {
	t.Parallel()
	parts := []*Part{spoilt(t)}
	for _, query := range []string{"ab", "cd", "ef", "gh", "gi", "gj",
		"gk"} {
		_, err := Across(nil, parts, query, 5)
		if !errors.Is(err, segment.ErrDamaged) {
			t.Errorf("%q: %v", query, err)
		}
	}
	if hits, err := Across(nil, parts, "ab", 0); err != nil || hits != nil {
		t.Errorf("no limit: %v %v", hits, err)
	}
}

// TestPartsNumber checks where hits say they are, and what a part counts.
//
//	tests: Across, Part.Live, Part.Dead, Part.Without, Index.Len
//	behaviour: a hit names its part and number, and the dead are not live
//	ft:id=karl.search.parts.numbers
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestPartsNumber(t *testing.T) {
	t.Parallel()
	x := New()
	x.Add(3, "ab cd")
	x.Add(9, "ab running")
	path := filepath.Join(t.TempDir(), "s")
	w, err := segment.Create(path, 0, unsynced)
	if err != nil {
		t.Fatal(err)
	}
	if err := x.Write(w, none); err != nil {
		t.Fatal(err)
	}
	s, err := w.Finish()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Release()
	p := NewPart(s)
	memory := New()
	memory.Add(12, "ab")
	hits, err := Across(memory, []*Part{p}, "ab", 5)
	if err != nil || len(hits) != 3 {
		t.Fatal(hits, err)
	}
	placed(t, []*Part{p}, hits)
	less := p.Without(0)
	if p.Live() != 2 || less.Live() != 1 || !less.Dead(0) || less.Dead(1) ||
		p.Dead(0) || memory.Len() != 1 {
		t.Error("counted", p.Live(), less.Live(), memory.Len())
	}
	var ids []int64
	for _, h := range hits {
		ids = append(ids, h.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []int64{3, 9, 12}) {
		t.Error(ids)
	}
}

// TestPartsOrder writes an index whose documents came out of order.
//
//	tests: Index.Write
//	behaviour: a segment is not written of documents out of order
//	anti-test of: TestPartsAsOne
//	ft:id=karl.search.parts.order
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestPartsOrder(t *testing.T) {
	t.Parallel()
	x := New()
	x.Add(9, "ab")
	x.Add(3, "cd")
	w, err := segment.Create(filepath.Join(t.TempDir(), "s"), 0, unsynced)
	if err != nil {
		t.Fatal(err)
	}
	if err := x.Write(w, none); !errors.Is(err, errOrder) {
		t.Error(err)
	}
	if err := w.Abort(); err != nil {
		t.Error(err)
	}
}

// FuzzText indexes any text at all, which must survive a segment and be
// found by itself.
//
//	tests: Index.Add, Index.Write, Across
//	behaviour: any text is found through a segment as it is in memory
//	ft:id=karl.search.parts.fuzz_text
//	ft:role=fuzz
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestPartsSpoilt
//	added: 2026-12-22
func FuzzText(f *testing.F) {
	for _, c := range tokenCases {
		f.Add(c.text)
	}
	unquote := strings.NewReplacer(`"`, " ", "“", " ", "”", " ", "„", " ")
	f.Fuzz(func(t *testing.T, text string) {
		x := filled(text)
		query := `"` + unquote.Replace(text) + `"`
		p := segmented(t, x)
		got, err := Across(nil, []*Part{p}, query, 1)
		if err != nil {
			t.Fatal(err)
		}
		for i := range got {
			got[i].Part = InMemory
		}
		same(t, query, got, x.Search(query, 1))
		if terms, _ := termsOf(text); len(terms) > 0 && len(got) != 1 {
			t.Errorf("%q does not find itself", text)
		}
	})
}

// segmented writes an index to a segment and reads its words.
func segmented(t *testing.T, x *Index) *Part {
	t.Helper()
	w, err := segment.Create(filepath.Join(t.TempDir(), "s"), 0, unsynced)
	if err != nil {
		t.Fatal(err)
	}
	if err := x.Write(w, none); err != nil {
		t.Fatal(err)
	}
	s, err := w.Finish()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Release)
	return NewPart(s)
}

// TestEach holds what Each shows to what Across finds.
//
//	tests: Each, Match.Matched, Held.ID
//	behaviour: every match is shown once, scored and placed as Across has it
//	anti-test of: TestPartsSpoilt
//	ft:id=karl.search.parts.each
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=property
//	ft:objective=none
//	added: 2026-12-23
func TestEach(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	rapid.Check(t, func(t *rapid.T) {
		s := drawSplit(t, dir)
		defer func() {
			for _, p := range s.parts {
				p.Segment().Release()
			}
		}()
		query := drawQuery(t)
		want, err := Across(s.memory, s.parts, query, 1000)
		var got []Hit
		h := Hold(s.memory, query)
		err2 := h.Each(s.parts, func(m *Match) {
			got = append(got, Hit{ID: m.ID, Score: m.Score,
				Cover: m.Cover, Has: m.Has, Matched: m.Matched(),
				Part: m.Part, Number: m.Number})
			if m.Part == InMemory && h.ID(m.Number) != m.ID {
				t.Fatal("placed in memory at", m.Number)
			}
		})
		slices.SortFunc(got, better)
		if err != nil || err2 != nil || len(got)+len(want) > 0 &&
			!reflect.DeepEqual(got, want) {
			t.Fatalf("%q: %v %v\ngot  %v\nwant %v", query, err, err2,
				got, want)
		}
	})
}

// shownBy is every match a held query shows, best first.
func shownBy(t *rapid.T, h *Held, parts []*Part) []Hit {
	var got []Hit
	err := h.Each(parts, func(m *Match) {
		got = append(got, Hit{ID: m.ID, Score: m.Score,
			Cover: m.Cover, Has: m.Has, Matched: m.Matched(),
			Part: m.Part, Number: m.Number})
		if m.Part == InMemory && h.ID(m.Number) != m.ID {
			t.Fatal("placed in memory at", m.Number)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(got, better)
	return got
}

// churn replaces one document so often that the lists are rebuilt.
func churn(x *Index, id int64) {
	for range 2 * compactAt {
		x.Add(id, "run running runs ran")
	}
}

// TestHeldStands holds a query, changes the index in every way it can be
// changed, and asks again.
//
//	tests: Hold, Held.Each, Held.ID
//	behaviour: a held query shows what was there when it was held
//	anti-test of: TestEach
//	ft:id=karl.search.held.stands
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=property
//	ft:objective=none
//	added: 2026-12-23
func TestHeldStands(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	rapid.Check(t, func(t *rapid.T) {
		s := drawSplit(t, dir)
		parts := slices.Clone(s.parts)
		defer func() {
			for _, p := range parts {
				p.Segment().Release()
			}
		}()
		query := drawQuery(t)
		h := Hold(s.memory, query)
		want := shownBy(t, h, parts)
		for range rapid.IntRange(1, 30).Draw(t, "changes") {
			switch rapid.IntRange(0, 11).Draw(t, "change") {
			case 0:
				churn(s.memory, s.next)
			case 1, 2, 3:
				s.remove(t)
			default:
				s.add(t)
			}
		}
		if got := shownBy(t, h, parts); !reflect.DeepEqual(got, want) {
			t.Fatalf("%q\nnow  %v\nwas  %v", query, got, want)
		}
	})
}

// TestHeldWhileAdding walks a held query as documents are added, replaced
// and removed beside it, for the race detector to watch.
//
//	tests: Held.Each, Index.Add, Index.Remove
//	behaviour: a held query is walked while the index is written
//	ft:id=karl.search.held.beside
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=concurrency
//	ft:objective=none
//	ft:no-antitest=TestHeldStands
//	added: 2026-12-23
func TestHeldWhileAdding(t *testing.T) {
	t.Parallel()
	x := New()
	for id := range int64(500) {
		x.Add(id, "run running runs ran")
	}
	h := Hold(x, "running")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for id := range int64(3 * compactAt) {
			x.Add(500+id%40, "run running runs ran")
			x.Remove(id % 500)
		}
	}()
	for walking := true; walking; {
		n := 0
		if err := h.Each(nil, func(*Match) { n++ }); err != nil || n != 500 {
			t.Fatal(n, err)
		}
		select {
		case <-done:
			walking = false
		default:
		}
	}
}

// torn is a part of two documents with lists that stop in the middle of
// their second entry, or of their first.
func torn(t *testing.T) *Part {
	t.Helper()
	w, err := segment.Create(filepath.Join(t.TempDir(), "s"), 0, unsynced)
	if err != nil {
		t.Fatal(err)
	}
	w.Doc(1, 1, nil)
	w.Doc(2, 1, nil)
	// A list of one document, once, at the first place.
	of := func(number uint32) []byte {
		var p postings
		p.add(number, []occurrence{{width: 1}})
		return p.buf
	}
	cut := append(of(0), 0x80)
	w.Dict(termsName)
	w.Add([]byte(stemMark+"cat"), appendEntry(nil, 1, 1, of(1)))
	w.Add([]byte(stemMark+"owl"), appendEntry(nil, 1, 1, of(1)))
	w.Add([]byte("ab"), appendEntry(nil, 1, 0, cut))
	w.Add([]byte("cats"), appendEntry(nil, 1, 0, []byte{0x80}))
	w.Add([]byte("owls"), appendEntry(nil, 1, 0, cut))
	w.Dict(stemsName)
	w.Add([]byte("cat"), []byte("cats"))
	w.Add([]byte("owl"), []byte("owls"))
	s, err := w.Finish()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Release)
	return NewPart(s)
}

// TestAListCutShortIsRefused searches lists that stop part way: walked for
// a term, for another word of a stem, and to count the living.
//
//	tests: cursor.whole, ranking.load, ranking.has, Part.holders
//	behaviour: a list that cannot be read through is an error, not less
//	anti-test of: TestPartsAsOne
//	ft:id=karl.search.parts.torn
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestAListCutShortIsRefused(t *testing.T) {
	t.Parallel()
	whole := torn(t)
	for what, ask := range map[string]struct {
		part  *Part
		query string
	}{
		"a term":                  {whole, "ab"},
		"a form, from the start":  {whole, "cat"},
		"a form, further on":      {whole, "owl"},
		"counting what is living": {whole.Without(1), "ab"},
	} {
		hits, err := Across(nil, []*Part{ask.part}, ask.query, 5)
		if !errors.Is(err, segment.ErrDamaged) {
			t.Error(what, hits, err)
		}
	}
}
