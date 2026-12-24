package search

import (
	"bytes"
	"slices"
	"strings"
)

// This is the English stemmer known as Porter2, written from the Snowball
// project's published description of it. The step names are theirs. A y
// that acts as a consonant is held as a capital while it works.

// exceptions are whole words the rules would get wrong.
var exceptions = map[string]string{
	"skis": "ski", "skies": "sky", "idly": "idl", "gently": "gentl",
	"ugly": "ugli", "early": "earli", "only": "onli", "singly": "singl",
	"sky": "sky", "news": "news", "howe": "howe", "atlas": "atlas",
	"cosmos": "cosmos", "bias": "bias", "andes": "andes",
}

// starts are beginnings after which the first region starts at once.
var starts = [...]string{"gener", "commun", "arsen", "past", "univers",
	"later", "emerg", "organ", "inter"}

// stemmer is a word being stemmed.
type stemmer struct {
	// w is the word so far.
	w []byte
	// r1 and r2 are where the two regions that suffixes must lie in start.
	r1, r2 int
}

// isEnglish reports whether a folded word is all small ascii letters and
// apostrophes, which is all the stemmer is for.
func isEnglish(word string) bool {
	for i := range len(word) {
		c := word[i]
		if (c < 'a' || c > 'z') && c != '\'' {
			return false
		}
	}
	return word != ""
}

// stem gives the stem of an English word. Short words are their own.
func stem(word string) string {
	if fixed, found := exceptions[word]; found {
		return fixed
	}
	if len(word) < 3 {
		return word
	}
	s := stemmer{w: []byte(word)}
	s.prepare()
	s.possessive()
	s.plural()
	s.participle()
	s.finalY()
	s.longSuffix()
	s.middleSuffix()
	s.lastSuffix()
	s.tail()
	// Most words are their own stems, and need no copy.
	if string(s.w) == word {
		return word
	}
	return strings.ReplaceAll(string(s.w), "Y", "y")
}

// vowel reports whether c is one. A consonant y is a capital, so is not.
func vowel(c byte) bool {
	return strings.IndexByte("aeiouy", c) >= 0
}

// prepare drops a leading apostrophe, marks consonant ys, and finds the
// regions.
func (s *stemmer) prepare() {
	if s.w[0] == '\'' {
		s.w = s.w[1:]
	}
	for i, c := range s.w {
		if c == 'y' && (i == 0 || vowel(s.w[i-1])) {
			s.w[i] = 'Y'
		}
	}
	s.r1 = s.after(0)
	for _, start := range starts {
		if bytes.HasPrefix(s.w, []byte(start)) {
			s.r1 = len(start)
		}
	}
	s.r2 = s.after(s.r1)
}

// after is the place following the first consonant that follows a vowel,
// looking from from, or the end of the word.
func (s *stemmer) after(from int) int {
	seen := false
	for i := from; i < len(s.w); i++ {
		if vowel(s.w[i]) {
			seen = true
		} else if seen {
			return i + 1
		}
	}
	return len(s.w)
}

// longest is the longest of the suffixes that ends the word, or empty.
func (s *stemmer) longest(suffixes ...string) string {
	found := ""
	for _, suffix := range suffixes {
		if len(suffix) > len(found) && s.ends(suffix) {
			found = suffix
		}
	}
	return found
}

// ends reports whether the word ends with suffix.
func (s *stemmer) ends(suffix string) bool {
	n := len(s.w) - len(suffix)
	return n >= 0 && string(s.w[n:]) == suffix
}

// before is the word without its last n letters.
func (s *stemmer) before(n int) []byte {
	return s.w[:max(len(s.w)-n, 0)]
}

// swap replaces the last n letters.
func (s *stemmer) swap(n int, with string) {
	s.w = append(s.before(n), with...)
}

// shortSyllable reports whether w ends in one: a consonant, a vowel and a
// consonant other than w, x or y, or a vowel and consonant that are all.
func shortSyllable(w []byte) bool {
	n := len(w)
	switch {
	case bytes.HasSuffix(w, []byte("past")):
		return true
	case n == 2:
		return vowel(w[0]) && !vowel(w[1])
	case n < 3 || strings.IndexByte("wxY", w[n-1]) >= 0:
		return false
	}
	return !vowel(w[n-3]) && vowel(w[n-2]) && !vowel(w[n-1])
}

// hasVowel reports whether any of w is a vowel.
func hasVowel(w []byte) bool {
	return slices.ContainsFunc(w, vowel)
}

// possessive is step 0, which takes off apostrophes and s.
func (s *stemmer) possessive() {
	s.swap(len(s.longest("'", "'s", "'s'")), "")
}

// plural is step 1a.
func (s *stemmer) plural() {
	switch s.longest("sses", "ied", "ies", "s", "us", "ss") {
	case "sses":
		s.swap(2, "")
	case "ied", "ies":
		if len(s.before(3)) > 1 {
			s.swap(3, "i")
		} else {
			s.swap(3, "ie")
		}
	case "s":
		if hasVowel(s.before(2)) {
			s.swap(1, "")
		}
	}
}

// participle is step 1b, for the endings ed and ing.
func (s *stemmer) participle() {
	suffix := s.longest("eed", "eedly", "ed", "edly", "ing", "ingly")
	rest := s.before(len(suffix))
	switch {
	case suffix == "":
	case strings.HasPrefix(suffix, "eed"):
		s.agreed(suffix)
	case suffix == "ing" && len(rest) == 2 && rest[1] == 'y' &&
		!vowel(rest[0]):
		// As dying, lying and tying.
		s.w = append(rest[:1], "ie"...)
	case suffix == "ing" && keepsIng(string(rest)):
	case hasVowel(rest):
		s.w = rest
		s.mend()
	}
}

// keepsIng reports whether ing after rest is part of the word.
func keepsIng(rest string) bool {
	switch rest {
	case "inn", "out", "cann", "herr", "earr", "even":
		return true
	}
	return false
}

// agreed shortens eed to ee when it is far enough along.
func (s *stemmer) agreed(suffix string) {
	at := len(s.w) - len(suffix)
	if at < s.r1 {
		return
	}
	switch string(s.w[:at]) {
	case "proc", "exc", "succ":
		return
	}
	s.swap(len(suffix), "ee")
}

// mend repairs what is left once ed or ing has gone: an e put back, or a
// doubled letter made single.
func (s *stemmer) mend() {
	switch {
	case s.ends("at") || s.ends("bl") || s.ends("iz"):
		s.w = append(s.w, 'e')
	case s.doubled():
		// As add, egg and odd, which keep both.
		if len(s.w) != 3 || strings.IndexByte("aeo", s.w[0]) < 0 {
			s.swap(1, "")
		}
	case len(s.w) == s.r1 && shortSyllable(s.w):
		s.w = append(s.w, 'e')
	}
}

// doubled reports whether the word ends in one of the doubled letters.
func (s *stemmer) doubled() bool {
	n := len(s.w)
	return n > 1 && s.w[n-1] == s.w[n-2] &&
		strings.IndexByte("bdfgmnprt", s.w[n-1]) >= 0
}

// finalY is step 1c: a y after a consonant becomes an i.
func (s *stemmer) finalY() {
	n := len(s.w)
	if n > 2 && (s.w[n-1] == 'y' || s.w[n-1] == 'Y') && !vowel(s.w[n-2]) {
		s.w[n-1] = 'i'
	}
}
