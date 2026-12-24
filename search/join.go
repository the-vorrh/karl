package search

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// hashDigits is the shortest hex word taken to be a full commit hash.
const hashDigits = 16

// shortHashes are the lengths at which people usually quote a hash.
var shortHashes = [...]int{7, 8, 12}

// builder gathers the compounds of one run.
type builder struct {
	// run is the trimmed text.
	run string
	// words are the run's words.
	words []word
	// g is the group being built.
	g group
}

// compoundGroup makes the group of a trimmed run of spaced text.
func compoundGroup(run string) group {
	b := builder{run: run, words: splitWords(run)}
	b.words = slices.DeleteFunc(b.words, func(w word) bool {
		return w.to-w.from > maxWord
	})
	if len(b.words) == 0 {
		return group{}
	}
	for _, w := range b.words {
		b.g.words = append(b.g.words, fold(run[w.from:w.to]))
	}
	if len(run) <= maxJoin {
		b.g.whole = fold(run)
		b.g.main = []string{b.g.whole}
	}
	// A lone word is all there is, apart from a hash's short forms.
	if len(b.words) > 1 || b.g.words[0] != b.g.whole {
		b.compounds()
	}
	b.hashes()
	b.possessives()
	return b.g
}

// compounds takes every compound the run holds.
func (b *builder) compounds() {
	b.named(0, len(b.run))
	if _, after, found := strings.Cut(b.run, "://"); found {
		b.named(len(b.run)-len(after), len(b.run))
	}
	start := 0
	for i, r := range b.run {
		if !splits(r, i == start) {
			continue
		}
		b.segment(start, i)
		start = i + utf8.RuneLen(r)
	}
	b.segment(start, len(b.run))
}

// splits reports whether r parts two pieces of a path, cite or address.
// A hash or an at sign that opens a piece stays with it.
func splits(r rune, first bool) bool {
	if r == '#' || r == '@' {
		return !first
	}
	return strings.ContainsRune(`/\:?&=`, r)
}

// segment takes one piece of a run, and any versions inside it.
func (b *builder) segment(from, to int) {
	piece := trim(b.run[from:to])
	if piece == "" {
		return
	}
	from += strings.Index(b.run[from:to], piece)
	b.named(from, from+len(piece))
	b.versions(from, from+len(piece))
}

// named takes run[from:to], and again without the marks it starts with.
func (b *builder) named(from, to int) {
	b.add(from, to)
	bare := strings.IndexFunc(b.run[from:to], isWordRune)
	if bare > 0 {
		b.add(from+bare, to)
	}
}

// add takes run[from:to] as a compound of the words it touches, so that
// v1.2 and 1.2 cover the same ones. A lone word again is left out.
func (b *builder) add(from, to int) {
	if to-from > maxJoin {
		return
	}
	first, _ := slices.BinarySearchFunc(b.words, from,
		func(w word, at int) int { return w.to - at - 1 })
	last := first
	for last < len(b.words) && b.words[last].to <= to {
		last++
	}
	if last == first {
		return
	}
	term := fold(b.run[from:to])
	if last-first == 1 && b.g.words[first] == term {
		return
	}
	b.push(join{term, first, last})
}

// push records a compound. One taken twice is dropped later.
func (b *builder) push(j join) {
	b.g.joins = append(b.g.joins, j)
}

// versions takes each dotted version in run[from:to] that starts the
// piece or follows a dash or underscore.
func (b *builder) versions(from, to int) {
	for at := from; at < to; at++ {
		if at > from && b.run[at-1] != '-' && b.run[at-1] != '_' {
			continue
		}
		size := versionLength(b.run[at:to])
		if size == 0 {
			continue
		}
		b.add(at, at+size)
		if b.run[at] == 'v' || b.run[at] == 'V' {
			b.add(at+1, at+size)
		}
	}
}

// versionLength is the length of the dotted version that starts s, with
// its optional v, or zero when none does.
func versionLength(s string) int {
	at := 0
	if at < len(s) && (s[at] == 'v' || s[at] == 'V') {
		at++
	}
	end := digitsFrom(s, at)
	dots := 0
	for end > at && end < len(s) && s[end] == '.' {
		next := digitsFrom(s, end+1)
		if next == end+1 {
			break
		}
		end, dots = next, dots+1
	}
	after, _ := utf8.DecodeRuneInString(s[end:])
	if dots == 0 || unicode.IsLetter(after) {
		return 0
	}
	return end
}

// digitsFrom is the offset after the ascii digits starting at at.
func digitsFrom(s string, at int) int {
	for at < len(s) && s[at] >= '0' && s[at] <= '9' {
		at++
	}
	return at
}

// hashes adds the short forms of any full hash, so that a long hash and
// a quoted short one find each other.
func (b *builder) hashes() {
	for i, w := range b.g.words {
		w = strings.TrimSuffix(w, "'s")
		if !isHash(w) {
			continue
		}
		for _, size := range shortHashes {
			b.push(join{w[:size], i, i + 1})
		}
	}
}

// possessives lays each term ending in an apostrophe and s over the same
// words without them, so that a name and its possessive find each other.
// It takes the s from it's and let's too, which does little harm.
func (b *builder) possessives() {
	for i, w := range b.g.words {
		if stem, found := strings.CutSuffix(w, "'s"); found {
			b.push(join{stem, i, i + 1})
		}
	}
	for _, j := range b.g.joins {
		if stem, found := strings.CutSuffix(j.term, "'s"); found {
			b.push(join{stem, j.from, j.to})
		}
	}
}

// isHash reports whether a folded word looks like a full hex hash: long,
// all hex, and holding both digits and letters.
func isHash(w string) bool {
	if len(w) < hashDigits {
		return false
	}
	if strings.Trim(w, "0123456789abcdef") != "" {
		return false
	}
	return strings.ContainsAny(w, "abcdef") &&
		strings.ContainsAny(w, "0123456789")
}
