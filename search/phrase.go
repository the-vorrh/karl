package search

import (
	"cmp"
	"slices"
)

// phrasesIn reports whether every quoted phrase is in the document.
func (r *ranking) phrasesIn(number uint64) bool {
	for _, phrase := range r.q.phrases {
		if !r.phraseIn(phrase, number) {
			return false
		}
	}
	return true
}

// couldHold reports whether the document has the terms for every run of
// a phrase, which is cheap to ask before reading any positions.
func (r *ranking) couldHold(phrase []unit, number uint64) bool {
	missing := func(i int) bool { return i != skipped && !r.on(i, number) }
	for _, u := range phrase {
		if u.gap > 0 || u.whole >= 0 && r.on(u.whole, number) {
			continue
		}
		if len(u.words) == 0 || slices.ContainsFunc(u.words, missing) {
			return false
		}
	}
	return true
}

// phraseIn tries each place the phrase could start, and stops at the
// first from which it can be followed to its end.
func (r *ranking) phraseIn(phrase []unit, number uint64) bool {
	if !r.couldHold(phrase, number) {
		return false
	}
	first := phrase[0]
	for _, s := range r.places(first.whole, number) {
		if r.follows(phrase, s.start, number) {
			return true
		}
	}
	// Or it starts where the first word that is kept says it does.
	k := slices.IndexFunc(first.words, func(i int) bool { return i >= 0 })
	if k < 0 {
		return false
	}
	for _, s := range r.places(first.words[k], number) {
		at := uint64(k)
		if s.start >= at && r.follows(phrase, s.start-at, number) {
			return true
		}
	}
	return false
}

// follows walks a phrase from one position, keeping the positions at
// which what has matched so far can end. There is rarely more than one.
func (r *ranking) follows(phrase []unit, start, number uint64) bool {
	reach, next := append(r.reach[:0], start), r.next[:0]
	// Both are kept for the next walk, whichever way round they end up.
	defer func() { r.reach, r.next = reach, next }()
	for _, u := range phrase {
		next = next[:0]
		for _, at := range reach {
			next = r.ends(next, u, at, number)
		}
		if len(next) == 0 {
			return false
		}
		reach, next = next, reach
	}
	return true
}

// ends adds to found where a run of a phrase can end if it starts at at:
// after a stop word, after one term, or after its words one by one.
func (r *ranking) ends(found []uint64, u unit, at, number uint64) []uint64 {
	if u.gap > 0 {
		return appendNew(found, at+u.gap)
	}
	if s, ok := spanAt(r.places(u.whole, number), at); ok {
		found = appendNew(found, s.end)
	}
	if len(u.words) > 0 && r.wordsAt(u.words, at, number) {
		found = appendNew(found, at+uint64(len(u.words)))
	}
	return found
}

// wordsAt reports whether words stand one after another from at. A term
// laid over several words does not count as one of them.
func (r *ranking) wordsAt(words []int, at, number uint64) bool {
	for i, w := range words {
		if w == skipped {
			continue
		}
		from := at + uint64(i)
		s, ok := spanAt(r.places(w, number), from)
		if !ok || s.end != from+1 {
			return false
		}
	}
	return true
}

// places lists where term i sits in the document, decoding it only once.
// A term of -1 is nowhere.
func (r *ranking) places(i int, number uint64) []span {
	if i < 0 || !r.on(i, number) {
		return nil
	}
	s := &r.streams[i]
	if len(s.decoded) == 0 {
		s.decoded = appendSpans(s.decoded, s.raw)
	}
	return s.decoded
}

// spanAt finds the span starting at a position, in a list ordered so.
func spanAt(list []span, start uint64) (span, bool) {
	i, found := slices.BinarySearchFunc(list, start,
		func(s span, start uint64) int {
			return cmp.Compare(s.start, start)
		})
	if !found {
		return span{}, false
	}
	return list[i], true
}

// appendNew appends v unless it is there already.
func appendNew(list []uint64, v uint64) []uint64 {
	if slices.Contains(list, v) {
		return list
	}
	return append(list, v)
}
