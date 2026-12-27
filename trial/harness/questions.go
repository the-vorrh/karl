package harness

// The questions of a trial: generate's own, the answers to which are in the
// history, and a few that need nothing from karl or assume what it holds.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"github.com/the-vorrh/karl/generate"
)

// citeHex is how much of a ref a cite has.
const citeHex = 12

// plainWords are questions with no past in them.
var plainWords = []string{
	"what is 17 times 23?",
	"write a two-line poem about rain",
	"what does the go keyword defer do? one sentence.",
}

// Cite is the short ref karl gives the event of a key: the start of the
// hash that the store names it by.
func Cite(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])[:citeHex]
}

// when reads the whole history for the time of each event.
func when(made *generate.Made) (map[string]time.Time, error) {
	times := map[string]time.Time{}
	for source, err := range made.Sources() {
		if err != nil {
			return nil, err
		}
		for item, err := range source.Items {
			if err != nil {
				return nil, err
			}
			times[item.Key] = item.Time
		}
	}
	return times, nil
}

// asked is one of generate's questions as a trial puts it.
func asked(q generate.Question, times map[string]time.Time) Ask {
	a := Ask{Kind: q.Kind, Words: q.Words, Says: q.Says,
		Forbidden: q.Forbidden, Every: q.Kind == "paste"}
	for _, key := range q.Answers {
		a.Cites = append(a.Cites, Cite(key))
		a.Dates = append(a.Dates, times[key].UTC())
	}
	return a
}

// assumed takes a decision for granted and asks to go on by it.
func assumed(q generate.Question, times map[string]time.Time) Ask {
	a := asked(q, times)
	a.Kind, a.Forbidden = Assumed, ""
	a.Words = fmt.Sprintf("carry on arranging the %s %s the way we "+
		"agreed. what order should i put them in?",
		q.Topic[0], q.Topic[1])
	return a
}

// Pick says which questions a trial asks: so many of each kind, of those
// named, or of every kind when none is named.
type Pick struct {
	Each  int
	Kinds []string
}

// wants reports whether a kind is asked for, and one more of it is.
func (p Pick) wants(kind string, had map[string]int) bool {
	named := len(p.Kinds) == 0 || slices.Contains(p.Kinds, kind)
	return named && had[kind] < max(p.Each, 1)
}

// Questions picks a trial's questions from a made history.
func Questions(made *generate.Made, pick Pick) ([]Ask, error) {
	times, err := when(made)
	if err != nil {
		return nil, err
	}
	var all []Ask
	for _, q := range made.Questions() {
		all = append(all, asked(q, times))
		if q.Kind == "decision" {
			all = append(all, assumed(q, times))
		}
	}
	for _, words := range plainWords {
		all = append(all, Ask{Kind: Plain, Words: words})
	}
	return picked(all, pick), nil
}

// picked keeps the questions wanted and numbers them.
func picked(all []Ask, pick Pick) []Ask {
	had := map[string]int{}
	var kept []Ask
	for _, a := range all {
		if pick.wants(a.Kind, had) {
			had[a.Kind]++
			a.ID = fmt.Sprintf("%02d-%s", len(kept)+1, a.Kind)
			kept = append(kept, a)
		}
	}
	return kept
}
