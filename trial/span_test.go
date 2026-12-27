// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package trial_test

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// source is one source read in full.
type source struct {
	session stream.Session
	name    string
	items   []stream.Item
}

// read reads every source, with the name that stands for each.
func read(t *testing.T, all []stream.Source) []source {
	t.Helper()
	var got []source
	for _, from := range all {
		s := source{session: from.Session}
		for item, err := range from.Items {
			if err != nil {
				t.Fatal(err)
			}
			name := item.Event.GetName()
			if name.GetKind() == vulturev1.NameKind_NAME_KIND_AGENT {
				s.name = name.GetText()
			}
			s.items = append(s.items, item)
		}
		got = append(got, s)
	}
	return got
}

// followed says whether a span takes in the n-th source.
func followed(all []source, n int, span stream.Span) bool {
	s := all[n]
	top := s.session.About.GetParentSession() == ""
	if len(span.Who) == 0 {
		return span.Subs || top
	}
	for _, who := range span.Who {
		named := who.Name != "" && who.Name == s.name && (span.Subs || top)
		if who.Session == s.session.Key || named {
			return true
		}
	}
	parent := slices.IndexFunc(all, func(p source) bool {
		return p.session.About.GetId() == s.session.About.GetParentSession()
	})
	return span.Subs && !top && followed(all, parent, span)
}

// within says whether an item passes a span's times, kinds and roles.
func within(item stream.Item, span stream.Span) bool {
	early := !span.From.IsZero() && item.Time.Before(span.From)
	late := !span.To.IsZero() && !item.Time.Before(span.To)
	kind := stream.KindOf(item.Event)
	other := len(span.Kinds) > 0 && !slices.Contains(span.Kinds, kind)
	role := item.Event.GetTurn().GetRole()
	unsaid := len(span.Roles) > 0 &&
		(!item.Event.HasTurn() || !slices.Contains(span.Roles, role))
	return !early && !late && !other && !unsaid
}

// row is an event a brute reading found, and what orders it.
type row struct {
	item     stream.Item
	sid      int
	position int64
}

// brute reads a span out of the sources, in the order the store promises.
func brute(all []source, span stream.Span) []string {
	var rows []row
	seen, sessions := map[string]bool{}, 0
	for n, s := range all {
		if !followed(all, n, span) {
			continue
		}
		sessions++
		for _, item := range s.items {
			if !seen[item.Key] && within(item, span) {
				rows = append(rows, row{item, n, item.Position})
			}
			seen[item.Key] = true
		}
	}
	timed := len(span.Who) == 0 || sessions != 1 ||
		!span.From.IsZero() || !span.To.IsZero()
	slices.SortFunc(rows, func(a, b row) int {
		if c := a.item.Time.Compare(b.item.Time); timed && c != 0 {
			return c
		}
		return cmp.Or(a.sid-b.sid, cmp.Compare(a.position, b.position))
	})
	keys := []string{}
	for _, r := range rows {
		keys = append(keys, refOf(r.item.Key))
	}
	return keys
}

// spans are cuts of many sorts across a made stream.
func spans(w *world, all []source) []stream.Span {
	p := w.made.Plan()
	third := p.To.Sub(p.From) / 3
	got := []stream.Span{
		{}, {Subs: true}, {From: p.From.Add(third)}, {To: p.To.Add(-third)},
		{From: p.From.Add(third), To: p.To.Add(-third)},
		{Kinds: []stream.Kind{stream.Call, stream.Finding}, Subs: true},
		{Roles: []vulturev1.Role{vulturev1.Role_ROLE_USER}},
	}
	// A span that begins and ends on the very times of two events.
	first, last := all[0].items[10].Time, all[0].items[20].Time
	got = append(got, stream.Span{From: first, To: last})
	for _, q := range w.made.Questions() {
		got = append(got, q.Span)
	}
	for _, s := range all {
		one := []stream.Who{{Session: s.session.Key}}
		got = append(got, stream.Span{Who: one},
			stream.Span{Who: one, Subs: true})
		if s.name != "" {
			who := []stream.Who{{Name: s.name}, {Name: all[0].name}}
			got = append(got, stream.Span{Who: who, From: p.From},
				stream.Span{Who: who[:1], Subs: true})
		}
	}
	return got
}

// TestSpans checks the store's spans against a reading of the stream.
//
//	tests: collect.Run, Store.Span
//	behaviour: each span of the stored stream is what the sources hold
//	ft:id=karl.trial.spans
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestSpans(t *testing.T) {
	t.Parallel()
	w := filled(t, small)
	all := read(t, w.sources)
	tried := map[string]bool{}
	for _, span := range spans(w, all) {
		if name := fmt.Sprintf("%v", span); tried[name] {
			continue
		} else {
			tried[name] = true
		}
		got, err := w.store.Span(context.Background(), span, every)
		if err != nil {
			t.Fatal(err)
		}
		keys := []string{}
		for _, e := range got {
			keys = append(keys, e.Ref)
		}
		if want := brute(all, span); !slices.Equal(keys, want) {
			t.Fatalf("%+v: got %d, want %d", span, len(keys), len(want))
		}
	}
}
