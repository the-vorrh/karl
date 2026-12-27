package tool

import (
	"cmp"
	"slices"
	"strings"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// How long the words on a line of karl's may be.
const (
	// nameMost holds a name in a listing.
	nameMost = 24
	// toolMost holds a tool's name.
	toolMost = 16
	// snippetMost and snippetLeast bound the words quoted on a line.
	snippetMost  = 200
	snippetLeast = 40
)

// entry is one line of a listing, before its snippet is cut to fit.
type entry struct {
	// head is the cite, when and who.
	head string
	// event is what was said.
	event *vulturev1.Event
	// matched are the words to show in the snippet.
	matched []string
	// note follows the snippet, and brief stands for it when there is no
	// room.
	note, brief string
}

// holder is the hold to show for an event: the first by someone asked for,
// or else the first.
func (q *question) holder(s store.Stored) store.Held {
	asked := func(h store.Held) bool {
		return slices.ContainsFunc(q.span.Who, func(w stream.Who) bool {
			return w.Name != "" && w.Name == h.Name ||
				w.Session != "" && w.Session == h.Session.Key
		})
	}
	if i := slices.IndexFunc(s.Held, asked); i >= 0 {
		return s.Held[i]
	}
	if len(s.Held) > 0 {
		return s.Held[0]
	}
	return store.Held{}
}

// who is what a holder is called: its name, or else its platform and the
// start of its id.
func who(h store.Held) string {
	if h.Name != "" {
		return label(h.Name, nameMost)
	}
	id := label(h.Session.About.GetId(), 40)
	return label(h.Session.Platform, 12) + " " + id[:boundary(id, 8)]
}

// entryOf is the line of an event.
func (q *question) entryOf(s store.Stored, matched []string) entry {
	head := short(s) + " " + q.date(s.Time) + " " + q.speaker(s)
	return entry{head: head, event: s.Event, matched: matched}
}

// quoted writes a line whose words take at most room bytes.
func (e entry) quoted(room int) string {
	words := recall.Snippet(e.event, e.matched, room)
	if words == "" {
		return e.head + e.note
	}
	return e.head + " «" + unquoting.Replace(words) + "»" + e.note
}

// fixed is what a line takes besides its words.
func (e entry) fixed() int {
	return len(e.head) + len(e.note) + len(" «»\n")
}

// sheet is a listing being put together.
type sheet struct {
	// head comes before the lines, and tail after them.
	head, tail []string
	// lines are the events.
	lines []entry
	// most is the most bytes it takes, or zero for a find's.
	most int
	// spare are narrowings, dropped from the end when there is no room.
	spare []string
}

// used is what the sheet takes before any words are quoted.
func (p sheet) used() int {
	n := 0
	for _, text := range slices.Concat(p.head, p.tail, p.spare) {
		n += len(text) + 1
	}
	for _, e := range p.lines {
		n += e.fixed()
	}
	return n
}

// room is how many bytes of words each line may quote.
func (p sheet) room() int {
	return (cmp.Or(p.most, findMost) - p.used()) / max(len(p.lines), 1)
}

// render fits the sheet. Snippets are shortened first, then narrowings and
// lines past the third are dropped, and then notes are made brief. A
// line's date and cite are never cut.
func (p sheet) render() string {
	for p.room() < snippetLeast && len(p.spare) > 0 {
		p.spare = p.spare[:len(p.spare)-1]
	}
	for p.room() < snippetLeast && len(p.lines) > best {
		p.lines = p.lines[:len(p.lines)-1]
	}
	if p.room() < snippetLeast {
		p.lines = slices.Clone(p.lines)
		for i := range p.lines {
			p.lines[i].note = p.lines[i].brief
		}
	}
	room := min(max(p.room(), 0), snippetMost)
	out := slices.Clone(p.head)
	for _, e := range p.lines {
		out = append(out, e.quoted(room))
	}
	return strings.Join(slices.Concat(out, p.tail, p.spare), "\n")
}

// copies says where else the same words were said, and how often, in full
// and in brief.
func (q *question) copies(f recall.Found) (full, brief string) {
	n := len(f.Also) + f.More
	if n == 0 {
		return "", ""
	}
	var shown []string
	for _, s := range f.Also[:min(len(f.Also), 2)] {
		also := store.Stored{Ref: s.Ref}
		shown = append(shown, short(also)+" "+q.day(s.Time))
	}
	brief = " +" + plural(n, "copy", "copies")
	full = brief + ": " + strings.Join(shown, ", ")
	if n > len(shown) {
		full += ", …"
	}
	return full, brief
}
