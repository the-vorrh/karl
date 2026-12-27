// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package search

import (
	"encoding/binary"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/the-vorrh/karl/search/segment"
	"pgregory.net/rapid"
)

// merged merges parts, their dead left out, and reads the words of the one
// made, or gives nothing when all were dead.
func merged(t *rapid.T, path string, parts []*Part) *Part {
	m := segment.Merging{Joins: Joins()}
	for _, p := range parts {
		m.Sources = append(m.Sources,
			segment.Source{Seg: p.Segment(), Dead: p.Dead})
	}
	s, err := segment.Merge(path, m, unsynced)
	if err != nil {
		t.Fatal(err)
	}
	if s == nil {
		return nil
	}
	return NewPart(s)
}

// answers is what a search gives, less where it found it.
func answers(t *rapid.T, x *Index, parts []*Part, query string) []Hit {
	hits, err := Across(x, parts, query, 100)
	if err != nil {
		t.Fatal(err)
	}
	for i := range hits {
		hits[i].Part, hits[i].Number = 0, 0
	}
	return hits
}

// TestMergedAsOne merges some of the parts of random documents, the dead
// among them, and holds searches to those of one index of them all. It
// merges a part that was itself merged.
//
//	tests: Joins, segment.Merge, Across
//	behaviour: merging makes no difference to a search
//	anti-test of: TestPartsSpoilt
//	ft:id=karl.search.merge.as-one
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=property
//	ft:objective=none
//	added: 2026-12-23
func TestMergedAsOne(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	rapid.Check(t, func(t *rapid.T) {
		s := drawSplit(t, dir)
		parts := s.parts
		for i := 0; len(parts) > 0 && i < 2; i++ {
			from := rapid.IntRange(0, len(parts)-1).Draw(t, "from")
			to := rapid.IntRange(from+1, len(parts)).Draw(t, "to")
			made := merged(t, filepath.Join(dir,
				"m"+string(rune('a'+i))), parts[from:to])
			next := append([]*Part{}, parts[:from]...)
			if made != nil {
				next = append(next, made)
			}
			for _, p := range parts[from:to] {
				p.Segment().Release()
			}
			parts = append(next, parts[to:]...)
		}
		defer func() {
			for _, p := range parts {
				p.Segment().Release()
			}
		}()
		for range 8 {
			query := drawQuery(t)
			want := answers(t, s.model, nil, query)
			got := answers(t, s.memory, parts, query)
			if !reflect.DeepEqual(got, want) && len(got)+len(want) > 0 {
				t.Fatalf("%q\ngot  %v\nwant %v", query, got, want)
			}
		}
	})
}

// TestAMergeRefusesANumberPastRoom joins lists whose numbers do not fit in
// the 32 bits a list is written in.
//
//	tests: Joins, postings.follow
//	behaviour: a number past 32 bits is damage, not another document's
//	anti-test of: TestMergedAsOne
//	ft:id=karl.search.merge.past_room
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAMergeRefusesANumberPastRoom(t *testing.T) {
	t.Parallel()
	const past = 1<<32 + 1
	// A list of one document, once, at the first place.
	of := func(number uint64) []byte {
		return append(binary.AppendUvarint(nil, number<<1|1), 0)
	}
	join := Joins()[termsName]
	for what, value := range map[string][]byte{
		"a document": appendEntry(nil, 1, 0, of(past)),
		"a count":    appendEntry(nil, past, 0, of(0)),
		"a last":     appendEntry(nil, 1, past, of(0)),
	} {
		err := segment.Guard(func() error {
			join(nil, []segment.Held{{Value: value}})
			return nil
		})
		if !errors.Is(err, segment.ErrDamaged) {
			t.Error(what, "past 32 bits was taken:", err)
		}
	}
}

// TestAMergeRefusesAListCutShort joins lists that stop part way, numbered
// from a base and one by one.
//
//	tests: Joins, postings.follow, cursor.whole
//	behaviour: a list that cannot be read is not merged as what was read
//	anti-test of: TestMergedAsOne
//	ft:id=karl.search.merge.torn
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAMergeRefusesAListCutShort(t *testing.T) {
	t.Parallel()
	join := Joins()[termsName]
	cut := appendEntry(nil, 1, 0, []byte{1, 0, 0x80})
	for what, held := range map[string]segment.Held{
		"from the start": {Value: appendEntry(nil, 1, 0, []byte{0x80})},
		"one by one": {Value: cut,
			Numbers: segment.Numbers{Each: []uint32{0}}},
	} {
		err := segment.Guard(func() error {
			join(nil, []segment.Held{held})
			return nil
		})
		if !errors.Is(err, segment.ErrDamaged) {
			t.Error(what, err)
		}
	}
}
