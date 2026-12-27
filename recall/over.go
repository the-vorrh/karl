package recall

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

const (
	// openers is how many of a stretch's first turns are read to find one
	// that tells what it is about, and telling the least words that do.
	openers = 4
	telling = 40
)

// stretch is turns of one session that follow each other, oldest first.
type stretch []member

// Over tells how a time went, oldest first: what was said in it is cut into
// at most so many stretches, each shown by a turn near its start. A person's
// turns are taken, or an agent's when no person spoke, unless the span says.
//
// Total counts the turns, and Moments the stretches there were before those
// with the least said were left out.
func (r *Recall) Over(
	ctx context.Context, span stream.Span, most int,
) (answer Answer, err error) {
	ctx, m := measure.Begin(ctx, "recall.over")
	defer m.End(&err)
	noteSpan(ctx, span)
	done, err := r.turn(ctx)
	if err != nil {
		return Answer{}, err
	}
	defer done()
	r.searching.Add(1)
	defer r.searching.Add(-1)
	whose := [][]stream.Speaker{span.Said}
	if len(span.Said) == 0 {
		whose = [][]stream.Speaker{{stream.Person},
			{stream.Agent, stream.Summary}}
	}
	for _, said := range whose {
		span.Said = said
		answer, err = r.over(ctx, span, most)
		if err != nil || answer.Total > 0 {
			break
		}
	}
	answer.Rereading = answer.Rereading || r.Rereading()
	measure.Add(ctx, "lines", int64(len(answer.Found)))
	return answer, err
}

// over is Over for the words of some speakers.
func (r *Recall) over(
	ctx context.Context, span stream.Span, most int,
) (Answer, error) {
	var answer Answer
	st := r.snapshot("")
	defer st.release()
	r.walking()
	answer.Damaged, answer.Rereading = st.damaged, st.rereading
	all, err := r.spoken(ctx, st, span, &answer)
	if err != nil {
		return Answer{}, fmt.Errorf("recall: over: %w", err)
	}
	answer.Total = len(all)
	cuts := stretches(all, most)
	answer.Moments = len(cuts)
	defer measure.Stage(ctx, "get")()
	for _, s := range fullest(cuts, most) {
		f, found, err := r.opener(ctx, s)
		if err != nil {
			return Answer{}, fmt.Errorf("recall: over: %w", err)
		}
		if !found {
			answer.Damaged++
			continue
		}
		f.Session = st.sessions[s[0].note.session]
		answer.Found = append(answer.Found, f)
	}
	return answer, nil
}

// spoken are the dated turns a span takes in, and counts in the answer
// those of no known sender.
func (r *Recall) spoken(
	ctx context.Context, st *snapshot, span stream.Span, answer *Answer,
) ([]member, error) {
	defer measure.Stage(ctx, "search")()
	w := &walk{st: st, tally: counts{map[int32]int{}, map[int]int{}}}
	w.span(span)
	var all []member
	each := func(id int64, n note) {
		if n.by == stream.NoSpeaker || lonely(n) {
			return
		}
		w.besides(n)
		if w.takes.takes(n) {
			all = append(all, member{id: id, note: n})
		}
	}
	err := segment.Guard(func() error {
		for id, n := range st.docs {
			each(id, n)
		}
		for _, p := range st.pieces {
			p.each(each)
		}
		return nil
	})
	answer.Unsigned = w.nameless
	return all, r.faulted(err)
}

// stretches cuts turns where a session was quiet too long. While there are
// fewer than most, the one with the most said is cut again.
func stretches(all []member, most int) []stretch {
	slices.SortFunc(all, func(a, b member) int {
		return cmp.Or(cmp.Compare(a.note.session, b.note.session),
			cmp.Compare(a.note.at, b.note.at),
			compareRefs(a.note.ref, b.note.ref))
	})
	var cuts []stretch
	start := 0
	for i := 1; i <= len(all); i++ {
		if i < len(all) && near(all[i-1], all[i]) &&
			all[i-1].note.session == all[i].note.session {
			continue
		}
		cuts = append(cuts, stretch(all[start:i:i]))
		start = i
	}
	for len(cuts) > 0 && len(cuts) < most {
		at := 0
		for i := range cuts {
			if len(cuts[i]) > len(cuts[at]) {
				at = i
			}
		}
		if len(cuts[at]) < 2 {
			break
		}
		a, b := cuts[at].halve()
		cuts[at] = a
		cuts = append(cuts, b)
	}
	return cuts
}

// halve cuts a stretch at the longest quiet in the middle half of it.
func (s stretch) halve() (stretch, stretch) {
	from, to := max(1, len(s)/4), max(1, len(s)-len(s)/4-1)
	at := from
	quiet := func(i int) int64 { return s[i].note.at - s[i-1].note.at }
	for i := from; i <= to; i++ {
		if quiet(i) > quiet(at) {
			at = i
		}
	}
	return s[:at:at], s[at:]
}

// fullest keeps the so many stretches with the most said, oldest first.
func fullest(cuts []stretch, most int) []stretch {
	start := func(a, b stretch) int {
		return cmp.Or(cmp.Compare(a[0].note.at, b[0].note.at),
			compareRefs(a[0].note.ref, b[0].note.ref))
	}
	slices.SortFunc(cuts, func(a, b stretch) int {
		return cmp.Or(len(b)-len(a), start(a, b))
	})
	kept := cuts[:min(len(cuts), max(most, 0))]
	slices.SortFunc(kept, start)
	return kept
}

// opener is a stretch as it is shown, by the first of its opening turns
// that has enough words, and otherwise the one with the most. It is not
// found when none of those can be read.
func (r *Recall) opener(ctx context.Context, s stretch) (Found, bool, error) {
	ids := make([]int64, 0, openers)
	for _, m := range s[:min(len(s), openers)] {
		ids = append(ids, m.id)
	}
	got, err := r.singly(ctx, ids)
	if err != nil || len(got) == 0 {
		return Found{}, false, err
	}
	best, longest := got[0], -1
	for _, one := range got {
		n := len(oneLine(plain(one)))
		if n > longest {
			best, longest = one, n
		}
		if n >= telling {
			break
		}
	}
	last := s[len(s)-1].note.at
	return Found{Stored: best, Matches: len(s),
		First:   time.UnixMicro(s[0].note.at).UTC(),
		Last:    time.UnixMicro(last).UTC(),
		Snippet: Snippet(best.Event, nil, snippetBytes)}, true, nil
}

// plain is what a turn says, or nothing for a command typed to a harness,
// which tells little of what was talked about.
func plain(s store.Stored) string {
	text := words(s.Event)
	if strings.HasPrefix(text, "<command-") {
		return ""
	}
	return text
}
