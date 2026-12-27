// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package generate_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// read is one source read in full.
type read struct {
	session       stream.Session
	stamp, origin string
	whole         bool
	// called has each name the session was given, the present one last.
	called []string
	// all is every item, and items those that are not a name or a record.
	all, items []stream.Item
}

// name is what the session is called now.
func (r read) name() string {
	if len(r.called) == 0 {
		return ""
	}
	return r.called[len(r.called)-1]
}

// parent is the id of the session that started it.
func (r read) parent() string {
	return r.session.About.GetParentSession()
}

// textOf is the words an event holds.
func textOf(e *vulturev1.Event) string {
	switch {
	case e.HasTurn():
		turn := e.GetTurn()
		return strings.Join(append(turn.GetTexts(),
			turn.GetThinking()...), "\n")
	case e.HasCall():
		return e.GetCall().GetInput()
	case e.HasResult():
		return e.GetResult().GetContent()
	}
	return e.GetName().GetText()
}

// readAll reads every source.
func readAll(t testing.TB, m *generate.Made) []read {
	t.Helper()
	var all []read
	for source, err := range m.Sources() {
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, readOne(t, source))
	}
	return all
}

// readOne reads one source.
func readOne(t testing.TB, source stream.Source) read {
	t.Helper()
	r := read{session: source.Session, stamp: source.Stamp,
		origin: source.Origin, whole: source.Whole}
	for item, err := range source.Items {
		if err != nil {
			t.Fatal(err)
		}
		r.all = append(r.all, item)
		switch e := item.Event; {
		case e.HasName():
			agent := vulturev1.NameKind_NAME_KIND_AGENT
			if e.GetName().GetKind() == agent {
				r.called = append(r.called, e.GetName().GetText())
			}
		case !e.HasRecord():
			r.items = append(r.items, item)
		}
	}
	return r
}

// holding is an event and the sessions that hold it, by index.
type holding struct {
	item     stream.Item
	sessions []int
}

// index is every event of a stream by its key.
func index(all []read) map[string]holding {
	got := map[string]holding{}
	for n, r := range all {
		for _, item := range r.all {
			h := got[item.Key]
			h.item = item
			h.sessions = append(h.sessions, n)
			got[item.Key] = h
		}
	}
	return got
}

// followed says whether a span takes in the n-th session.
func followed(all []read, n int, span stream.Span) bool {
	r := all[n]
	if len(span.Who) == 0 {
		return span.Subs || r.parent() == ""
	}
	for _, who := range span.Who {
		if who.Session == r.session.Key {
			return true
		}
		named := who.Name != "" && who.Name == r.name()
		if named && (span.Subs || r.parent() == "") {
			return true
		}
	}
	return span.Subs && childFollowed(all, r, span)
}

// childFollowed says whether the parent of a session is followed.
func childFollowed(all []read, r read, span stream.Span) bool {
	of := func(p read) bool { return p.session.About.GetId() == r.parent() }
	n := slices.IndexFunc(all, of)
	return r.parent() != "" && n >= 0 && followed(all, n, span)
}

// within says whether an item passes a span's times.
func within(item stream.Item, span stream.Span) bool {
	early := !span.From.IsZero() && item.Time.Before(span.From)
	late := !span.To.IsZero() && !item.Time.Before(span.To)
	return !early && !late
}

// printed is a whole stream and its answer key, written out.
func printed(t testing.TB, m *generate.Made) string {
	t.Helper()
	var out strings.Builder
	stable := proto.MarshalOptions{Deterministic: true}
	for _, r := range readAll(t, m) {
		about, err := stable.Marshal(r.session.About)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&out, "%s %s %s %x\n", r.session.Key, r.stamp,
			r.origin, about)
		for _, item := range r.all {
			event, err := stable.Marshal(item.Event)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintln(&out, item.Key, item.Time, item.Medium,
				item.Position, fmt.Sprintf("%x", event))
		}
	}
	for _, q := range m.Questions() {
		fmt.Fprintf(&out, "%+v\n", q)
	}
	return out.String()
}
