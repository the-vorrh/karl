// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"go.uber.org/mock/gomock"
)

// What mail does with a store and an index is tested beside them, in e2e.
// These hold what it asks of each, and in what order.

// TestPlace moves a reader's place when its receipt comes back, and not
// before.
//
//	tests: question.deliver, Received, question.topics, got.mark
//	behaviour: a place moves from where it was read, once the mail has come
//	ft:id=karl.tool.mail.place
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-26
func TestPlace(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	k.Now = func() time.Time { return day(60) }
	s := &shelf{}
	e := s.put("bo", "b1", said("$km$ada$the buffer moved"))
	some := gomock.Any()
	const was = "1.0 2031-02-01T14:00:00Z"
	hers := stream.Span{Who: []stream.Who{{Name: "ada"}},
		Said: []stream.Speaker{stream.Agent}, From: day(60).Add(-oldMail)}
	new := stream.Span{Said: []stream.Speaker{stream.Agent,
		stream.Person}, From: day(-2).Add(-lateMail)}
	gomock.InOrder(
		m.recall.EXPECT().Since(some, "km", int64(0), hers, batch).
			Return(recall.News{Last: 1}, nil),
		m.store.EXPECT().Mark(some, "mail:ada").Return(was, nil),
		m.recall.EXPECT().Since(some, "km", int64(0), new, batch).
			Return(recall.News{Events: []store.Stored{e}, Last: 1}, nil))
	text, slip := Give(t.Context(), k, decoded(t, `{"mail":"ada"}`))
	want(t, text, mailMost, "«the buffer moved»")
	// Nothing has moved it so far, or the mock would have refused.
	m.store.EXPECT().MoveMark(some, "mail:ada", was,
		"2.0 2031-02-01T15:02:00Z").Return(true, nil)
	if err := Received(t.Context(), k, slip); err != nil {
		t.Fatal(err)
	}
}

// TestAntiPlace has no receipt when there is nothing to lose.
//
//	tests: question.deliver, question.mail
//	behaviour: with no mail the place moves at once, and a look moves none
//	anti-test of: TestPlace
//	ft:id=karl.tool.mail.place.none
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-26
func TestAntiPlace(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	k.Now = func() time.Time { return day(60) }
	some := gomock.Any()
	m.recall.EXPECT().Since(some, some, some, some, some).Times(5).
		Return(recall.News{Last: 7}, nil)
	m.store.EXPECT().Mark(some, "mail:ada").Return("", nil)
	m.store.EXPECT().MoveMark(some, "mail:ada", "",
		"8.0 2031-02-01T15:02:00Z").Return(true, nil)
	// The first asks for topics and mail, a look at a time for the same,
	// and a topic for itself alone.
	for _, request := range []string{`{"mail":"ada"}`,
		`{"mail":"ada","from":"2031-02-01"}`, `{"mail":"kelp"}`} {
		text, slip := Give(t.Context(), k, decoded(t, request))
		if slip != "" || HasMail(text) {
			t.Errorf("%s: %q with %q", request, text, slip)
		}
	}
}

// TestMailFails says what went wrong, and lets the next ask at once.
//
//	tests: question.mail, question.deliver, Received, check
//	behaviour: a failure is said and holds nothing, and odd requests refused
//	ft:id=karl.tool.mail.fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-26
func TestMailFails(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	k.Desk = &Desk{keep: time.Minute}
	some, broken := gomock.Any(), errors.New("made up")
	since := func(err error) *gomock.Call {
		return m.recall.EXPECT().Since(some, some, some, some, some).
			Return(recall.News{}, err)
	}
	marked := func(err error) *gomock.Call {
		return m.store.EXPECT().Mark(some, some).Return("", err)
	}
	// An ask reads the topics, then the mark, then the mail.
	gomock.InOrder(since(broken), since(nil), marked(broken), since(nil),
		marked(nil), since(broken))
	for range 3 {
		want(t, ask(t, k, `{"mail":"ada"}`), mailMost,
			"karl failed: made up")
	}
	for request, says := range map[string]string{
		`{"mail":"ada","find":"x"}`: "mail goes alone",
		`{"mail":"two words"}`:      "mail is your name, or a topic",
		`{"mail":"kelp@odd"}`:       "no such part",
	} {
		want(t, ask(t, k, request), helpMost, says)
	}
	for _, slip := range []string{"", "made up", `{"place":"claude:x"}`,
		`{"place":"mail:ada","to":"made up"}`} {
		if err := Received(t.Context(), k, slip); err == nil {
			t.Errorf("%q was taken for a receipt", slip)
		}
	}
	m.store.EXPECT().MoveMark(some, some, some, some).Return(false, broken)
	slip, err := json.Marshal(receipt{"mail:ada", "",
		got{spot{8, 0}, day(1)}.mark()})
	if err != nil {
		t.Fatal(err)
	}
	if err := Received(t.Context(), k, string(slip)); err == nil {
		t.Error("a place that could not be moved was said to have been")
	}
}

// TestDesk holds one reader's mail for one asker.
//
//	tests: Desk.take, Desk.try, Desk.returned, hold.free, hold.await
//	behaviour: a hold ends with its receipt, its time or its failure
//	ft:id=karl.tool.mail.desk
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=race-safe
//	ft:objective=none
//	added: 2026-12-26
func TestDesk(t *testing.T) {
	t.Parallel()
	d := &Desk{keep: time.Minute}
	take := func() *hold {
		t.Helper()
		h, err := d.take(t.Context(), "mail:ada")
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	take().free()
	take().await("slip")
	d.returned("mail:ada", "slip")
	// Another's time does not wait on hers, and hers ends by itself.
	if _, err := d.take(t.Context(), "mail:bo"); err != nil {
		t.Fatal(err)
	}
	d.keep = time.Millisecond
	first := take()
	second := take()
	// One whose time is up ends nothing of the next one's.
	d.keep = time.Minute
	second.free()
	third := take()
	first.free()
	if d.held["mail:ada"] != third {
		t.Error("a hold that was over ended another")
	}
}

// TestAntiDesk refuses a second asker while there is a first.
//
//	tests: Desk.take, Desk.returned
//	behaviour: a wait ends with its asker, and no odd receipt ends a hold
//	anti-test of: TestDesk
//	ft:id=karl.tool.mail.desk.waits
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=race-safe
//	ft:objective=none
//	added: 2026-12-26
func TestAntiDesk(t *testing.T) {
	t.Parallel()
	d := &Desk{keep: time.Minute}
	h, err := d.take(t.Context(), "mail:ada")
	if err != nil {
		t.Fatal(err)
	}
	h.await("slip")
	d.returned("mail:ada", "another")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, err := d.take(ctx, "mail:ada"); !errors.Is(err,
		context.DeadlineExceeded) {
		t.Errorf("two have the same mail: %v", err)
	}
}

// TestMailLate holds how far back a reader looks.
//
//	tests: got.since, readGot, got.mark, readSpot
//	behaviour: a day at first, a day before the last look, two weeks at most
//	ft:id=karl.tool.mail.late
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-26
func TestMailLate(t *testing.T) {
	t.Parallel()
	now, next := day(0), spot{7, 2}
	for name, c := range map[string]struct {
		mark string
		next spot
		from time.Time
	}{
		"never":  {"", spot{}, now.Add(-firstMail)},
		"spoilt": {"made up", spot{}, now.Add(-firstMail)},
		"earlier": {got{next, now.Add(-time.Hour)}.mark(), next,
			now.Add(-25 * time.Hour)},
		"long ago": {got{next, now.AddDate(-1, 0, 0)}.mark(), next,
			now.Add(-oldMail)},
	} {
		g := readGot(c.mark)
		if from := g.since(now); g.spot != c.next || !from.Equal(c.from) {
			t.Errorf("%s: %s from %s", name, g.spot, from)
		}
	}
}

// TestHasMail tells an agent's own mail from a topic's and from none.
//
//	tests: HasMail
//	behaviour: only mail that is counted as read holds an agent back
//	ft:id=karl.tool.mail.has
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-26
func TestHasMail(t *testing.T) {
	t.Parallel()
	q := &question{}
	some := &bag{letters: []entry{{head: "#1 bo", note: "hello"}}}
	for _, c := range []struct {
		who reader
		b   *bag
		has bool
	}{{reader{name: "ada"}, some, true}, {reader{name: "ada"}, &bag{}, false},
		{reader{topic: "kelp"}, some, false},
		{reader{topic: "for"}, some, false}} {
		if got := c.b.render(q, c.who, ""); HasMail(got) != c.has {
			t.Errorf("%q", got)
		}
	}
}
