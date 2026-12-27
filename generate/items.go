package generate

import (
	"fmt"
	"time"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// mediums are how a person's words come when not through the harness.
var mediums = []string{"vendetta", "irc"}

// writer gives out the items of one session, counting their places.
type writer struct {
	m *Made
	s *session
	// position is that of the last item given.
	position int64
	yield    func(stream.Item) bool
	// stopped is set once the reader wants no more.
	stopped bool
}

// items gives a session's events in order, names and records among them,
// until told to stop.
func (m *Made) items(s *session, yield func(stream.Item) bool) {
	w := &writer{m: m, s: s, yield: yield}
	for i := 0; i < s.events && !w.stopped; i++ {
		owner := s
		if i < s.shared {
			owner = &m.sessions[s.fork]
		}
		if i == 0 {
			w.begin(owner)
		} else if i == owner.events/2 {
			w.move(owner)
		}
		w.body(owner, i)
	}
	w.deliver()
}

// begin gives what comes before a session's first event: where it runs,
// its name and its title.
func (w *writer) begin(owner *session) {
	w.record(owner, 0)
	first := w.s.name
	if w.s.former != "" {
		first = w.s.former
	}
	if first != "" {
		w.name(vulturev1.NameKind_NAME_KIND_AGENT, first, 0)
	}
	if w.s.title != "" {
		w.name(vulturev1.NameKind_NAME_KIND_CUSTOM_TITLE, w.s.title, 1)
	}
}

// move gives what changes at a session's middle: its directory, and the
// name of an agent that is renamed.
func (w *writer) move(owner *session) {
	w.record(owner, 1)
	if w.s.former != "" {
		w.name(vulturev1.NameKind_NAME_KIND_AGENT, w.s.name, 2)
	}
}

// give places an event after those already given.
func (w *writer) give(
	key, medium string, at time.Time,
	event func(*vulturev1.Cite) *vulturev1.Event,
) {
	if w.stopped {
		return
	}
	w.position++
	cite := vulturev1.Cite_builder{
		Session: new(nativeID(w.s.n)), Line: new(w.position),
		Record: new(key),
	}.Build()
	w.stopped = !w.yield(stream.Item{
		Key: key, Time: at, Medium: medium, Position: w.position,
		Event: event(cite),
	})
}

// record is where the session runs as of one half of it. The first tells
// what the session is.
func (w *writer) record(owner *session, half int) {
	i := half * owner.events / 2
	const of = "made-%x/%d/record/%d"
	key := fmt.Sprintf(of, w.m.plan.Seed, owner.n, half)
	at := w.m.timeOf(owner, i)
	w.give(key, "", at, func(c *vulturev1.Cite) *vulturev1.Event {
		b := vulturev1.Record_builder{
			Cite: c, Type: new("user"), Time: timestamppb.New(at),
			Uuid: new(key), Cwd: new(w.m.cwd(owner, half)),
			GitBranch: new("made-branch"), Version: new("made-1"),
		}
		if half == 0 {
			b.About = w.m.about(owner)
		}
		return vulturev1.Event_builder{Record: b.Build()}.Build()
	})
}

// name is a name given to the session. The which tells its names apart.
func (w *writer) name(kind vulturev1.NameKind, text string, which int) {
	key := fmt.Sprintf("made-%x/%d/name/%d", w.m.plan.Seed, w.s.n, which)
	at := w.m.timeOf(w.s, which/2*w.s.events/2)
	w.give(key, "", at, func(c *vulturev1.Cite) *vulturev1.Event {
		return vulturev1.Event_builder{Name: vulturev1.Name_builder{
			Cite: c, Kind: &kind, Text: &text,
		}.Build()}.Build()
	})
}

// body is the i-th event of the owner, at its place here.
func (w *writer) body(owner *session, i int) {
	at := w.m.timeOf(owner, i)
	got := w.m.content(owner, i)
	what := w.m.slotOf(owner, i)
	w.give(w.m.keyOf(owner, i), w.m.medium(owner, i), at,
		func(c *vulturev1.Cite) *vulturev1.Event {
			when := timestamppb.New(at)
			return event(owner, i, what, got, c, when)
		})
}

// medium is how the i-th event came: now and then a person's words come
// from elsewhere than the harness, as the first of all always does, so
// that no stream is without one.
func (m *Made) medium(s *session, i int) string {
	r := m.draw(s.n, 1<<31+i)
	first := s.n == 0 && i == 0
	if m.slotOf(s, i) != asks || !first && r.IntN(8) != 0 {
		return ""
	}
	return pick(r, mediums)
}

// event makes vulture's event for a slot.
func event(
	s *session, i int, what slot, got filled,
	cite *vulturev1.Cite, at *timestamppb.Timestamp,
) *vulturev1.Event {
	var b vulturev1.Event_builder
	switch what {
	case calls:
		b.Call = call(s.n, i, got, cite, at)
	case gives:
		b.Result = answer(s.n, i-1, got, cite, at)
	case cuts:
		b.Boundary = vulturev1.Boundary_builder{Cite: cite, Time: at,
			TokensBefore: new(int64(90_000))}.Build()
	case lost:
		b.Finding = finding(i, cite)
	case declines:
		b.Refusal = vulturev1.Refusal_builder{Cite: cite, Time: at,
			Code: new("made-refusal")}.Build()
	default:
		b.Turn = turn(s, what, got.text, cite, at)
	}
	return b.Build()
}

// call is a tool call.
func call(
	n, i int, got filled,
	cite *vulturev1.Cite, at *timestamppb.Timestamp,
) *vulturev1.Call {
	return vulturev1.Call_builder{
		Cite: cite, Time: at, Tool: &got.tool, Id: new(callID(n, i)),
		Input: &got.text, Bytes: new(int64(len(got.text))),
	}.Build()
}

// answer is the whole result of the call at i.
func answer(
	n, i int, got filled,
	cite *vulturev1.Cite, at *timestamppb.Timestamp,
) *vulturev1.Result {
	of := vulturev1.Cite_builder{Record: new(callID(n, i))}.Build()
	return vulturev1.Result_builder{
		Cite: cite, Call: of, Time: at, CallId: new(callID(n, i)),
		Error: &got.failed, Content: &got.text,
		Bytes: new(int64(len(got.text))),
	}.Build()
}

// finding is something that could not be read, of one of two sorts, by the
// exchange it is in.
func finding(i int, cite *vulturev1.Cite) *vulturev1.Finding {
	if i/blockSize%2 == 0 {
		kind := vulturev1.FindingKind_FINDING_KIND_UNREADABLE
		b := vulturev1.Finding_builder{Cite: cite, Kind: &kind}
		return b.Build()
	}
	kind := vulturev1.FindingKind_FINDING_KIND_OVER_CAP
	return vulturev1.Finding_builder{Cite: cite, Kind: &kind,
		Count: new(int64(1<<24 + i))}.Build()
}

// turnKinds are the kind of turn for each slot that is one.
var turnKinds = map[slot]vulturev1.TurnKind{
	asks:    vulturev1.TurnKind_TURN_KIND_TYPED,
	says:    vulturev1.TurnKind_TURN_KIND_PLAIN,
	thinks:  vulturev1.TurnKind_TURN_KIND_PLAIN,
	uses:    vulturev1.TurnKind_TURN_KIND_TOOL_USE,
	sums:    vulturev1.TurnKind_TURN_KIND_SUMMARY,
	reminds: vulturev1.TurnKind_TURN_KIND_HARNESS,
}

// turn is something said or thought.
func turn(
	s *session, what slot, text string,
	cite *vulturev1.Cite, at *timestamppb.Timestamp,
) *vulturev1.Turn {
	kind, role := turnKinds[what], vulturev1.Role_ROLE_USER
	b := vulturev1.Turn_builder{
		Cite: cite, Time: at, Kind: &kind, Role: &role,
		Bytes: new(int64(len(text))),
	}
	if what == says || what == thinks || what == uses {
		role = vulturev1.Role_ROLE_ASSISTANT
		b.Model = new("made-model-" + platforms[s.platform])
	}
	if what == thinks || what == uses {
		b.Thinking = []string{text}
	} else {
		b.Texts = []string{text}
	}
	return b.Build()
}
