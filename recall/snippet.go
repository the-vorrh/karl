package recall

import (
	"bytes"
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// ellipsis marks where a snippet was cut.
const ellipsis = "…"

// perTerm bounds how many places of one term are weighed.
const perTerm = 1000

// escapes are terminal control sequences, which old transcripts hold.
var escapes = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]` +
	`|\x1b\][^\x07\x1b]*(\x07|\x1b\\)?` +
	`|\x1b[PX^_][^\x1b]*(\x1b\\)?` +
	`|\x1b[ -/]*[0-~]?`)

// spot is where a term sits in a text, in bytes.
type spot struct {
	from, to, term int
}

// Snippet is a stretch of an event's words around where the matched terms
// are thickest, on one line and in at most limit bytes. An ellipsis marks
// each cut, and a limit too small for any words gives only that.
func Snippet(e *vulturev1.Event, matched []string, limit int) string {
	text := oneLine(words(e))
	if len(text) <= limit {
		return text
	}
	budget := limit - 2*len(ellipsis)
	if budget < 1 {
		if limit < len(ellipsis) {
			return ""
		}
		return ellipsis
	}
	from, to := densest(spots(text, matched), budget)
	return cut(text, from, to, budget)
}

// oneLine strips escapes and controls, and makes each run of space one.
// It is one pass, holding one copy.
func oneLine(text string) string {
	text = strings.ToValidUTF8(text, "�")
	text = escapes.ReplaceAllString(text, " ")
	var out strings.Builder
	out.Grow(len(text))
	spaced := false
	for _, r := range text {
		if r = printable(r); unicode.IsSpace(r) {
			spaced = out.Len() > 0
			continue
		}
		if spaced {
			out.WriteByte(' ')
			spaced = false
		}
		out.WriteRune(r)
	}
	return out.String()
}

// printable turns what could steer a terminal into a space. The joiner
// that holds some emoji together stays.
func printable(r rune) rune {
	const joiner = '\u200d'
	if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) && r != joiner {
		return ' '
	}
	return r
}

// cut takes budget bytes of text with from and to in the middle, or from
// from when they are further apart than that.
func cut(text string, from, to, budget int) string {
	start := from - max(budget-(to-from), 0)/2
	start = max(min(start, len(text)-budget), 0)
	end := start + budget
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	for end < len(text) && !utf8.RuneStart(text[end]) {
		end--
	}
	out := strings.TrimSpace(text[start:max(end, start)])
	if start > 0 {
		out = ellipsis + out
	}
	if end < len(text) {
		out += ellipsis
	}
	return out
}

// foldWindow is how much of a text is folded at once. Folding holds two
// numbers for every character, so a long text is not folded whole.
const foldWindow = 64 << 10

// folded is a stretch of text in one case, with the way back to it.
type folded struct {
	text []byte
	// at and from hold, for each rune, its offset here and in the
	// stretch, and end with the two lengths.
	at, from []int
}

// foldRune matches letters as search does.
func foldRune(r rune) rune {
	if r == '’' || r == 'ʼ' {
		return '\''
	}
	return unicode.ToLower(unicode.ToUpper(r))
}

// fold puts a stretch into one case, in place of the one before.
func (f *folded) fold(text string) {
	f.text, f.at, f.from = f.text[:0], f.at[:0], f.from[:0]
	for i, r := range text {
		f.at, f.from = append(f.at, len(f.text)), append(f.from, i)
		f.text = utf8.AppendRune(f.text, foldRune(r))
	}
	f.at, f.from = append(f.at, len(f.text)), append(f.from, len(text))
}

// original is the offset in the stretch of an offset in the folded one.
func (f *folded) original(at int) int {
	i, _ := slices.BinarySearch(f.at, at)
	return f.from[i]
}

// offset is the offset in the folded stretch of one in the stretch.
func (f *folded) offset(at int) int {
	i, _ := slices.BinarySearch(f.from, at)
	return f.at[i]
}

// seek is one term being sought through a text, a window at a time.
type seek struct {
	// term is folded.
	term []byte
	// next is where in the text the last place ends.
	next  int
	found []spot
}

// look takes the places of the term in a window that starts at start, going
// on from the last place taken.
func (of *seek) look(f *folded, start, n int) {
	at := f.offset(max(of.next-start, 0))
	for len(of.term) > 0 && len(of.found) < perTerm {
		i := bytes.Index(f.text[at:], of.term)
		if i < 0 {
			return
		}
		from := at + i
		at = from + len(of.term)
		s := spot{start + f.original(from), start + f.original(at), n}
		of.found, of.next = append(of.found, s), s.to
	}
}

// spots finds the terms in a text, in order of place. Whole words are
// preferred, and parts of words used only when there are none.
func spots(text string, terms []string) []spot {
	return spotsBy(text, terms, foldWindow)
}

// spotsBy is spots, folding so many bytes at once.
func spotsBy(text string, terms []string, size int) []spot {
	all, reach := make([]seek, len(terms)), 0
	for n, term := range terms {
		all[n].term = []byte(strings.Map(foldRune, term))
		// A folded byte is at most a rune of text, so a window that
		// reaches this far on holds whole each place begun in it.
		reach = max(reach, utf8.UTFMax*len(all[n].term))
	}
	var f folded
	for start := 0; start < len(text); {
		end := runeAt(text, start+size)
		f.fold(text[start:runeAt(text, end+reach)])
		for n := range all {
			all[n].look(&f, start, n)
		}
		start = end
	}
	return preferred(text, all)
}

// runeAt is the first start of a rune at or after at, or the end.
func runeAt(text string, at int) int {
	for at < len(text) && !utf8.RuneStart(text[at]) {
		at++
	}
	return min(at, len(text))
}

// preferred puts the places of every term in order, keeping those that are
// whole words if any are.
func preferred(text string, all []seek) []spot {
	var whole, every []spot
	for _, each := range all {
		for _, s := range each.found {
			if alone(text, s) {
				whole = append(whole, s)
			}
			every = append(every, s)
		}
	}
	if len(whole) > 0 {
		every = whole
	}
	slices.SortFunc(every, func(a, b spot) int {
		return cmp.Or(a.from-b.from, a.to-b.to)
	})
	return every
}

// alone tells whether a spot is not part of a longer word.
func alone(text string, s spot) bool {
	before, _ := utf8.DecodeLastRuneInString(text[:s.from])
	after, _ := utf8.DecodeRuneInString(text[s.to:])
	inWord := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	}
	return !inWord(before) && !inWord(after)
}

// window counts the spots inside a sliding stretch of text.
type window struct {
	terms map[int]int
	n     int
}

// count moves a spot into the window, or out with a step of -1.
func (w *window) count(s spot, step int) {
	w.n += step
	w.terms[s.term] += step
	if w.terms[s.term] == 0 {
		delete(w.terms, s.term)
	}
}

// densest finds the stretch of at most budget bytes with the most distinct
// terms, and then the most spots. With none it is the start.
func densest(all []spot, budget int) (from, to int) {
	w := window{terms: map[int]int{}}
	bestTerms, bestCount, next := 0, 0, 0
	for i, s := range all {
		for next < len(all) && all[next].to-s.from <= budget {
			w.count(all[next], 1)
			next++
		}
		if next <= i {
			// This one term is longer than the whole budget.
			if bestCount == 0 {
				from, to = s.from, s.to
			}
			next = i + 1
			continue
		}
		t := len(w.terms)
		if t > bestTerms || t == bestTerms && w.n > bestCount {
			bestTerms, bestCount = t, w.n
			from, to = s.from, all[next-1].to
		}
		w.count(s, -1)
	}
	return from, to
}
