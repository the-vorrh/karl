package tool

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/the-vorrh/karl/stream"
)

// namesMost is the most names one hint offers.
const namesMost = 2

// rereading warns that part of the index is being read again, and what to
// do about it, which matters most where nothing was found.
const rereading = "karl is rereading part of its index: matches may be " +
	"missing, so ask again later before relying on this"

// warned is that warning, when it is so.
func warned(short bool) []string {
	if !short {
		return nil
	}
	return []string{rereading}
}

// terse composes a short answer within its limit: a first line, what was
// skipped beside it, the warning when part of the index is being reread,
// and what else fits. The warning is always given: what was skipped gives
// way to it.
func terse(first, skipped string, short bool, more []string) string {
	room := helpMost
	for _, line := range warned(short) {
		room -= len(line) + 1
	}
	text := first
	if len(text)+len(skipped) <= room {
		text += skipped
	}
	for _, line := range warned(short) {
		text += "\n" + line
	}
	for _, line := range more {
		if len(text)+1+len(line) <= helpMost {
			text += "\n" + line
		}
	}
	return text
}

// helpers says how many matches were left out for being subagents'.
func helpers(n int) []string {
	if n == 0 {
		return nil
	}
	return []string{plural(n, "match", "matches") +
		` in subagents left out: add "all":true`}
}

// meant says which of the words looked for are names, as who takes them,
// since a name is seldom in what its bearer says.
func (q *question) meant() []string {
	known, ok := q.karl.Recall.(rostered)
	if !ok || q.req.Find == "" {
		return nil
	}
	words := apart(q.req.Find)
	var found, offered []string
	for _, name := range q.candidates(known.Called()) {
		if q.asks(name) || len(found) == namesMost ||
			!holds(words, name) {
			continue
		}
		found = append(found, label(name, nameMost))
		offered = append(offered, quoted(name))
	}
	if len(found) == 0 {
		return nil
	}
	kind := " is a name"
	if len(found) > 1 {
		kind = " are names"
	}
	line := fmt.Sprintf(`%s%s: {"who":[%s]}`, strings.Join(found, ", "),
		kind, strings.Join(offered, ","))
	return []string{line}
}

// candidates are the names a find's words may mean: the sessions', and the
// person's, unless an agent has it too or their words are already asked.
func (q *question) candidates(agents []string) []string {
	p := q.karl.Person
	if p == "" || q.span.Said != nil || q.both(p, agents) != nil {
		return agents
	}
	return append([]string{p}, agents...)
}

// asks reports whether a name is already among who is asked for.
func (q *question) asks(name string) bool {
	return slices.ContainsFunc(q.span.Who, func(w stream.Who) bool {
		return w.Name == name
	})
}

// apart is the words of a text, in small letters.
func apart(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// holds reports whether a name's words are among some, together.
func holds(words []string, name string) bool {
	of := apart(name)
	if len(of) == 0 || len(of) > len(words) {
		return false
	}
	for i := range len(words) - len(of) + 1 {
		if slices.Equal(words[i:i+len(of)], of) {
			return true
		}
	}
	return false
}

// rostered is a recall that knows what its sessions are called. What karl
// answers from is one.
type rostered interface {
	// Called are the names sessions are called, each once.
	Called() []string
}

// citeless reports whether text is a cite written without its #.
func citeless(text string) bool {
	ref, _, _ := strings.Cut(text, "+")
	if len(ref) < citeHex || len(ref) > 2*16 {
		return false
	}
	return strings.Trim(ref, "0123456789abcdef") == ""
}
