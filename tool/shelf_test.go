// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/karl/tool/toolmock"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"github.com/the-vorrh/vulture/cite"
	"go.uber.org/mock/gomock"
)

// day is a made up moment some minutes into 2031.
func day(minutes int) time.Time {
	start := time.Date(2031, 2, 1, 14, 2, 0, 0, time.UTC)
	return start.Add(time.Duration(minutes) * time.Minute)
}

// turn is what someone said.
func turn(role vulturev1.Role, text string) *vulturev1.Event {
	kind := vulturev1.TurnKind_TURN_KIND_PLAIN
	return vulturev1.Event_builder{Turn: vulturev1.Turn_builder{
		Role: &role, Kind: &kind, Texts: []string{text},
	}.Build()}.Build()
}

// said is what an agent said.
func said(text string) *vulturev1.Event {
	return turn(vulturev1.Role_ROLE_ASSISTANT, text)
}

// call is a tool call.
func call(tool, input, id string) *vulturev1.Event {
	return vulturev1.Event_builder{Call: vulturev1.Call_builder{
		Tool: &tool, Input: &input, Id: &id}.Build()}.Build()
}

// result is what a call gave.
func result(content, id string) *vulturev1.Event {
	return vulturev1.Event_builder{Result: vulturev1.Result_builder{
		Content: &content, CallId: &id}.Build()}.Build()
}

// held is a session's hold.
func held(name, id string, position int64) store.Held {
	about := &vulturev1.Session{}
	about.SetId(id)
	return store.Held{Name: name, Position: position,
		Session: stream.Session{Key: "claude:" + id, Platform: "claude",
			About: about}}
}

// shelf is made up events, for the mocks to answer from.
type shelf struct {
	events []store.Stored
}

// put adds an event to a session, a minute after the last.
func (s *shelf) put(name, session string, e *vulturev1.Event) store.Stored {
	n := len(s.events) + 1
	stored := store.Stored{ID: int64(n), Time: day(n), Event: e,
		Ref:  fmt.Sprintf("%012x%020x", n*7919, n),
		Held: []store.Held{held(name, session, int64(n))}}
	s.events = append(s.events, stored)
	return stored
}

// session lists a session's events.
func (s *shelf) session(key string) []store.Stored {
	return slices.DeleteFunc(slices.Clone(s.events),
		func(e store.Stored) bool { return position(e, key) == 0 })
}

// span gives a session's first events, or all of them.
func (s *shelf) span(
	_ context.Context, span stream.Span, limit int,
) ([]store.Stored, error) {
	got := s.events
	if len(span.Who) == 1 {
		got = s.session(span.Who[0].Session)
	}
	return got[:min(limit, len(got))], nil
}

// around gives an event's neighbours in its session.
func (s *shelf) around(
	_ context.Context, id int64, n int,
) ([]store.Stored, error) {
	all := s.session(s.events[id-1].Held[0].Session.Key)
	at := slices.IndexFunc(all, func(e store.Stored) bool {
		return e.ID == id
	})
	return slices.Clone(all[max(at-n, 0):min(at+n+1, len(all))]), nil
}

// refs gives the events whose refs begin so.
func (s *shelf) refs(
	_ context.Context, prefix string, limit int,
) ([]store.Stored, error) {
	got := slices.DeleteFunc(slices.Clone(s.events),
		func(e store.Stored) bool {
			return !strings.HasPrefix(e.Ref, prefix)
		})
	return got[:min(limit, len(got))], nil
}

// cited gives the events on a line, taken as the position.
func (s *shelf) cited(
	_ context.Context, ref *cite.Ref,
) ([]store.Stored, error) {
	if ref.Line() > int64(len(s.events)) {
		return nil, store.ErrNotFound
	}
	return s.events[ref.Line()-1 : ref.Line()], nil
}

// mocks are a recall and a store, with the times read in UTC, and what
// recall has not read.
type mocks struct {
	recall  *toolmock.MockRecall
	store   *toolmock.MockStore
	gaps    recall.Gaps
	gapsErr error
	// ids are the sessions the store knows each asked id to mean.
	ids map[string][]store.Identity
	// told is how recall says a time went.
	told recall.Answer
}

// reporter is what a test and a property both offer.
type reporter interface {
	// Helper marks the caller as a helper.
	Helper()
	// Errorf records a failure.
	Errorf(string, ...any)
	// Fatalf records one and stops.
	Fatalf(string, ...any)
}

// mocked makes mocks, and names the two made up agents.
func mocked(t reporter) (*mocks, Karl) {
	c := gomock.NewController(t)
	m := &mocks{recall: toolmock.NewMockRecall(c),
		store: toolmock.NewMockStore(c), ids: map[string][]store.Identity{}}
	m.store.EXPECT().Identify(gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, asked string) (
			[]store.Identity, error) {
			return m.ids[asked], nil
		})
	m.recall.EXPECT().Unreadable(gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(context.Context, stream.Span) (
			recall.Gaps, error) {
			return m.gaps, m.gapsErr
		})
	m.recall.EXPECT().Over(gomock.Any(), gomock.Any(), stretchesMost).
		AnyTimes().DoAndReturn(func(context.Context, stream.Span, int) (
		recall.Answer, error) {
		return m.told, nil
	})
	m.store.EXPECT().Names(gomock.Any()).AnyTimes().
		Return([]store.Named{{Name: "ada"}, {Name: "bo"}}, nil)
	return m, Karl{Recall: m.recall, Store: m.store, Zone: time.UTC}
}

// over has the store mock answer from a shelf.
func (m *mocks) over(s *shelf) {
	any := gomock.Any()
	for _, e := range s.events {
		for _, h := range e.Held {
			m.knows(h.Session.About.GetId(), h.Session.Key)
			m.knows(h.Session.Key, h.Session.Key)
		}
	}
	m.store.EXPECT().Span(any, any, any).AnyTimes().DoAndReturn(s.span)
	m.store.EXPECT().Around(any, any, any).AnyTimes().DoAndReturn(s.around)
	m.store.EXPECT().Refs(any, any, any).AnyTimes().DoAndReturn(s.refs)
	m.store.EXPECT().Cited(any, any).AnyTimes().DoAndReturn(s.cited)
}

// knows has an id mean the session with a key, a claude one.
func (m *mocks) knows(asked, key string) {
	m.ids[asked] = []store.Identity{{Key: key, Platform: "claude",
		Native: strings.TrimPrefix(key, "claude:")}}
}

// finds has recall answer every search with one answer.
func (m *mocks) finds(a recall.Answer) {
	any := gomock.Any()
	m.recall.EXPECT().Find(any, any, any, any).AnyTimes().Return(a, nil)
}

// decoded is a request given as JSON.
func decoded(t reporter, request string) Request {
	t.Helper()
	var req Request
	if err := json.Unmarshal([]byte(request), &req); err != nil {
		t.Fatalf("%s: %v", request, err)
	}
	return req
}

// ask answers a request given as JSON.
func ask(t reporter, k Karl, request string) string {
	t.Helper()
	return Answer(context.Background(), k, decoded(t, request))
}

// want checks an answer's size, and what it must and must not hold, where
// a leading ! means must not.
func want(t reporter, answer string, most int, parts ...string) {
	t.Helper()
	if len(answer) > most {
		t.Errorf("%d bytes, more than %d: %q", len(answer), most, answer)
	}
	for _, part := range parts {
		absent, not := strings.CutPrefix(part, "!")
		if not && strings.Contains(answer, absent) {
			t.Errorf("should not hold %q: %q", absent, answer)
		}
		if !not && !strings.Contains(answer, part) {
			t.Errorf("lacks %q: %q", part, answer)
		}
	}
}

// line is what recall finds in one moment.
func line(e store.Stored, lacks ...string) recall.Found {
	return recall.Found{Stored: e, Matches: 1, Lacks: lacks,
		Matched: []string{"schema"}}
}

// answer is what recall gives, with the moments all accounted for.
func answer(found ...recall.Found) recall.Answer {
	n := len(found)
	return recall.Answer{Found: found, Total: n, Moments: n}
}

// narrowing adds more than was given, tallied by who and month.
func narrowing(a recall.Answer, total int) recall.Answer {
	a.Total, a.Moments = total, total-1
	a.Tally = store.Tally{
		Who: []store.Count{{Value: "ada", N: total - 2},
			{Value: "", N: 1}, {Value: "bo", N: 1}},
		Months: []store.Count{{Value: "2031-02", N: total},
			{Value: "2031-03", N: 2}},
		Platforms: []store.Count{{Value: "claude", N: total}},
	}
	return a
}
