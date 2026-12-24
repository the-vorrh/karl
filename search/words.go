package search

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// word is a word of a run and where it sits there, in bytes.
type word struct {
	// from is the offset of its first byte.
	from int
	// to is the offset after its last byte.
	to int
}

// splitWords finds the words of a run.
func splitWords(run string) []word {
	var words []word
	start := -1
	for i, r := range run {
		inside := isWordRune(r) || isApostrophe(run, i, r)
		switch {
		case inside && start < 0:
			start = i
		case !inside && start >= 0:
			words = splitCase(words, run, start, i)
			start = -1
		}
	}
	if start >= 0 {
		words = splitCase(words, run, start, len(run))
	}
	return words
}

// isApostrophe reports whether the rune at i is an apostrophe inside a
// word: between letters, as in a contraction, or between a number and the
// s of its possessive, as in v2's.
func isApostrophe(run string, i int, r rune) bool {
	if r != '\'' && r != '’' && r != 'ʼ' {
		return false
	}
	rest := run[i+utf8.RuneLen(r):]
	before, _ := utf8.DecodeLastRuneInString(run[:i])
	after, size := utf8.DecodeRuneInString(rest)
	if unicode.IsNumber(before) {
		next, _ := utf8.DecodeRuneInString(rest[size:])
		return unicode.ToLower(after) == 's' && !isWordRune(next)
	}
	named := unicode.IsLetter(before) || unicode.IsMark(before)
	return named && unicode.IsLetter(after)
}

// splitCase appends the words of run[from:to], cut where the case says a
// new word of an identifier begins.
func splitCase(words []word, run string, from, to int) []word {
	start := from
	var last rune
	for i, r := range run[from:to] {
		at := from + i
		if at > start && startsWord(last, r, run[at:to]) {
			words = append(words, word{start, at})
			start = at
		}
		if !unicode.IsMark(r) {
			last = r
		}
	}
	return append(words, word{start, to})
}

// startsWord reports whether a word begins at r, the first rune of rest.
// A capital must be followed by two small letters to end a run of them,
// so that plurals such as IDs stay whole.
func startsWord(last, r rune, rest string) bool {
	if !unicode.IsUpper(r) {
		return false
	}
	small := smallAfter(rest)
	switch {
	case unicode.IsLower(last):
		return true
	case unicode.IsDigit(last):
		return small > 0
	}
	return unicode.IsUpper(last) && small > 1
}

// smallAfter counts, up to two, the small letters after the first rune.
func smallAfter(rest string) int {
	_, size := utf8.DecodeRuneInString(rest)
	count := 0
	for _, r := range rest[size:] {
		if !unicode.IsLower(r) || count == 2 {
			break
		}
		count++
	}
	return count
}

// trim cuts from a run the punctuation that belongs to the sentence
// around it rather than to the thing named.
func trim(run string) string {
	return trimLeft(trimRight(run))
}

// trimRight cuts closing punctuation. A plus or a hash that follows a
// letter stays, for the names of languages.
func trimRight(run string) string {
	for run != "" {
		r, size := utf8.DecodeLastRuneInString(run)
		switch {
		case r == '+' || r == '#':
			stem := strings.TrimRight(run, "+#")
			before, _ := utf8.DecodeLastRuneInString(stem)
			if unicode.IsLetter(before) {
				return run
			}
			run = stem
		case strings.ContainsRune(`.-:/\@=?&%~$'’ʼ`, r):
			run = run[:len(run)-size]
		default:
			return run
		}
	}
	return run
}

// trimLeft cuts opening punctuation, keeping the marks that are part of
// a name, as in --force, .env, ~/notes, $HOME and #12.
func trimLeft(run string) string {
	for run != "" {
		r, size := utf8.DecodeRuneInString(run)
		switch {
		case r == '.' || r == '-':
			rest := strings.TrimLeft(run, string(r))
			if keepsLead(r, len(run)-len(rest), rest) {
				return run
			}
			run = rest
		case strings.ContainsRune(`:=?&%+'’ʼ`, r):
			run = run[size:]
		default:
			return run
		}
	}
	return run
}

// keepsLead reports whether count dots or dashes before rest belong to
// it. Three dots are an ellipsis, and three dashes are a rule.
func keepsLead(mark rune, count int, rest string) bool {
	next, _ := utf8.DecodeRuneInString(rest)
	if count > 2 || rest == "" {
		return false
	}
	if mark == '-' {
		return isWordRune(next)
	}
	return isWordRune(next) || next == '/' || next == '_'
}
