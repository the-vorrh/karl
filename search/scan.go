package search

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxWord is the longest word indexed, in bytes. Longer runs are encoded
// data that nobody types, and would only bloat the term table.
const maxWord = 128

// maxJoin is the longest compound indexed, in bytes. It is long enough
// for a deep path or an address with a query.
const maxJoin = 512

// joiners are the marks that may hold the words of a compound together.
const joiners = `.-_/\:@#=?&%+~$'’ʼ`

// group is what one unbroken run of text yields.
type group struct {
	// main lists the terms that stand for the run itself.
	main []string
	// whole is the run folded, or empty when it has no single form.
	whole string
	// words are the run's words, folded, in order.
	words []string
	// joins are the compounds laid over those words.
	joins []join
	// named says it has a capital where a sentence did not call for one,
	// which hints at a name.
	named bool
	// capital says it has a capital at all.
	capital bool
	// shown says it is written as a name or an acronym, so that even a
	// stop word of it is meant.
	shown bool
}

// join is a compound term and the words it covers.
type join struct {
	// term is the compound, folded.
	term string
	// from is the index of the first word covered.
	from int
	// to is the index after the last word covered.
	to int
}

// class says which kind of run a rune belongs to.
type class int

const (
	// gap is a rune that separates runs.
	gap class = iota
	// spaced is a rune of text that puts spaces between its words.
	spaced
	// unspaced is a rune of text that does not.
	unspaced
)

// scanner cuts text into runs, keeping count of where sentences start.
type scanner struct {
	// emit takes each run's group.
	emit func(group)
	// opens says the next word starts a sentence.
	opens bool
}

// scan cuts text into runs and hands each one's group to emit.
func scan(text string, emit func(group)) {
	s := scanner{emit: emit, opens: true}
	start, kind := 0, gap
	for i, r := range text {
		next := classify(r, kind)
		if next == kind {
			continue
		}
		s.flush(text[start:i], kind)
		start, kind = i, next
	}
	s.flush(text[start:], kind)
}

// classify gives the class of r, which follows a rune of class prev.
func classify(r rune, prev class) class {
	switch {
	case isUnspaced(r), prev == unspaced && unicode.IsMark(r):
		return unspaced
	case isWordRune(r), strings.ContainsRune(joiners, r):
		return spaced
	}
	return gap
}

// flush turns a finished run into a group, if it holds any words.
func (s *scanner) flush(run string, kind class) {
	var g group
	switch kind {
	case spaced:
		g = compoundGroup(trim(run))
	case unspaced:
		g = pairGroup(run)
	case gap:
		s.opens = s.opens || strings.ContainsAny(run, "!\n。！？")
		return
	}
	if len(g.words) > 0 {
		g.capital = strings.IndexFunc(run, unicode.IsUpper) >= 0
		g.named = g.capital && !s.opens
		// English asks for the capital of I, so it says nothing there.
		g.shown = (g.named || shouted(run)) && g.whole != "i"
		s.emit(g)
		s.opens = false
	}
	s.opens = s.opens || endsSentence(run)
}

// shouted reports whether a run is two or more letters, all capitals, as
// an acronym is.
func shouted(run string) bool {
	letters := 0
	for _, r := range run {
		if unicode.IsLower(r) {
			return false
		}
		if unicode.IsUpper(r) {
			letters++
		}
	}
	return letters > 1
}

// endsSentence reports whether a run closes with a mark after which a
// capital says nothing, whatever quotes follow it.
func endsSentence(run string) bool {
	run = strings.TrimRight(run, `'’`)
	return strings.HasSuffix(run, ".") || strings.HasSuffix(run, "?") ||
		strings.HasSuffix(run, ":")
}

// isWordRune reports whether r can be part of a word. The modifier letter
// apostrophe is a letter to unicode, but folds to an apostrophe here, so
// it must be read as one or a word holding it could not be asked for.
func isWordRune(r rune) bool {
	if r == 'ʼ' {
		return false
	}
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
}

// isUnspaced reports whether r belongs to Chinese or Japanese writing.
// The long vowel marks are listed because no script table claims them.
func isUnspaced(r rune) bool {
	if r == 'ー' || r == 'ｰ' {
		return true
	}
	return isWordRune(r) &&
		unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
}

// fold gives the form under which a term is kept and looked up.
func fold(s string) string {
	return strings.Map(foldRune, s)
}

// foldRune lowers a rune by way of its capital, so that letters with two
// small forms meet, and makes the apostrophes one. A combining mark is
// left alone, since one of them has a letter for its capital.
func foldRune(r rune) rune {
	if r == '’' || r == 'ʼ' {
		return '\''
	}
	if unicode.IsMark(r) {
		return r
	}
	return unicode.ToLower(unicode.ToUpper(r))
}

// pairGroup makes each character of an unspaced run a word, and each
// neighbouring pair a compound, so that a longer query has something
// rarer than single characters to match.
func pairGroup(run string) group {
	var starts []int
	for i, r := range run {
		if i == 0 || !unicode.IsMark(r) {
			starts = append(starts, i)
		}
	}
	starts = append(starts, len(run))
	var g group
	for i := range len(starts) - 1 {
		char := run[starts[i]:starts[i+1]]
		g.words = append(g.words, fold(clip(char)))
	}
	for i := range len(g.words) - 1 {
		pair := g.words[i] + g.words[i+1]
		g.joins = append(g.joins, join{pair, i, i + 2})
		g.main = append(g.main, pair)
	}
	if len(g.main) == 0 {
		g.main = g.words
	}
	return g
}

// clip cuts short a character piled so high with marks that it would not
// fit a term.
func clip(char string) string {
	if len(char) <= maxWord {
		return char
	}
	end := maxWord
	for !utf8.RuneStart(char[end]) {
		end--
	}
	return char[:end]
}
