package search

import "strings"

// stopList are the little words that are in nearly every sentence. They
// are not indexed. Not and no are left out of it, since they turn a
// sentence's meaning round.
const stopList = `a am an and are as at be been being but by did do does
for from had has have he her him his i if in into is it it's its me my of
on or our she so such that that's the their them then there there's these
they this to too was we were will with you your`

// stops is stopList as a set.
var stops = func() map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(stopList) {
		set[word] = true
	}
	return set
}()

// isStop reports whether a folded word is one of them.
func isStop(word string) bool {
	return stops[word]
}

// stemMark sets a stem apart from a word spelled the same, so that a match
// by stem can count for less. No word can hold it.
const stemMark = "\x00"

// plain reports whether the run is one ordinary word, not a name of a
// path, flag, version or identifier.
func (g group) plain() bool {
	return len(g.words) == 1 && g.words[0] == g.whole
}

// stopped reports whether the run is nothing but a stop word.
func (g group) stopped() bool {
	return g.plain() && isStop(g.whole)
}

// stem gives the stem of the run, when it is a word to be stemmed.
func (g group) stem() (string, bool) {
	if !g.plain() || g.stopped() || !isEnglish(g.whole) {
		return "", false
	}
	return stem(g.whole), true
}

// stemForm gives the stem of an indexed term that is a word with a stem
// different from itself.
func stemForm(term string) (string, bool) {
	if !isEnglish(term) || isStop(term) {
		return "", false
	}
	s := stem(term)
	return s, s != term
}
