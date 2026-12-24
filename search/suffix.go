package search

import "strings"

// long are step 2's suffixes and what each becomes.
var long = map[string]string{
	"tional": "tion", "enci": "ence", "anci": "ance", "abli": "able",
	"entli": "ent", "izer": "ize", "ization": "ize", "ational": "ate",
	"ation": "ate", "ator": "ate", "alism": "al", "aliti": "al",
	"alli": "al", "fulness": "ful", "ousli": "ous", "ousness": "ous",
	"iveness": "ive", "iviti": "ive", "biliti": "ble", "bli": "ble",
	"ogist": "og", "ogi": "og", "fulli": "ful", "lessli": "less", "li": "",
}

// middle are step 3's.
var middle = map[string]string{
	"tional": "tion", "ational": "ate", "alize": "al", "icate": "ic",
	"iciti": "ic", "ical": "ic", "ful": "", "ness": "", "ative": "",
}

// last are step 4's, all of which are dropped.
var last = map[string]string{
	"al": "", "ance": "", "ence": "", "er": "", "ic": "", "able": "",
	"ible": "", "ant": "", "ement": "", "ment": "", "ent": "", "ism": "",
	"ate": "", "iti": "", "ous": "", "ive": "", "ize": "", "ion": "",
}

// longestSuffix is the longest, in letters, of any table's suffixes.
const longestSuffix = 7

// tabled finds the longest suffix in a table that ends the word, and gives
// its length, or zero. The lookup is written so as to copy nothing.
func (s *stemmer) tabled(table map[string]string) (int, string) {
	for n := min(longestSuffix, len(s.w)); n > 0; n-- {
		if with, found := table[string(s.w[len(s.w)-n:])]; found {
			return n, with
		}
	}
	return 0, ""
}

// follows reports whether the letter before a suffix of n letters is one
// of these.
func (s *stemmer) follows(n int, letters string) bool {
	w := s.before(n)
	return len(w) > 0 && strings.IndexByte(letters, w[len(w)-1]) >= 0
}

// longSuffix is step 2. Only the longest suffix is tried.
func (s *stemmer) longSuffix() {
	n, with := s.tabled(long)
	if n == 0 || len(s.w)-n < s.r1 {
		return
	}
	switch {
	case s.ends("ogi") && n == 3 && !s.follows(3, "l"):
	case n == 2 && s.ends("li") && !s.follows(2, "cdeghkmnrt"):
	default:
		s.swap(n, with)
	}
}

// middleSuffix is step 3.
func (s *stemmer) middleSuffix() {
	n, with := s.tabled(middle)
	at := len(s.w) - n
	if n == 0 || at < s.r1 || at < s.r2 && s.ends("ative") {
		return
	}
	s.swap(n, with)
}

// lastSuffix is step 4.
func (s *stemmer) lastSuffix() {
	n, _ := s.tabled(last)
	if n == 0 || len(s.w)-n < s.r2 {
		return
	}
	if n == 3 && s.ends("ion") && !s.follows(3, "st") {
		return
	}
	s.swap(n, "")
}

// tail is step 5, which tidies a last e or a doubled l.
func (s *stemmer) tail() {
	at := len(s.w) - 1
	switch {
	case s.ends("e"):
		if at >= s.r2 || at >= s.r1 && !shortSyllable(s.w[:at]) {
			s.swap(1, "")
		}
	case s.ends("ll") && at >= s.r2:
		s.swap(1, "")
	}
}
