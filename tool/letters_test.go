// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
)

// news is what recall gives when there are no more after these.
func news(events ...store.Stored) recall.News {
	n := recall.News{Events: events}
	for _, e := range events {
		n.Last = max(n.Last, e.ID)
	}
	return n
}

// hears has ada ask once: recall gives what she said herself, the store
// where she had got to, and recall what came after that.
func (m *mocks) hears(was string, own, came recall.News) []any {
	some := gomock.Any()
	after := max(readGot(was).id-1, 0)
	return []any{
		m.recall.EXPECT().Since(some, "km", int64(0), some, batch).
			Return(own, nil),
		m.store.EXPECT().Mark(some, "mail:ada").Return(was, nil),
		m.recall.EXPECT().Since(some, "km", after, some, batch).
			Return(came, nil)}
}

// moves has ada's place moved from one mark to another, or found moved.
func (m *mocks) moves(from, to string, moved bool) *gomock.Call {
	return m.store.EXPECT().MoveMark(gomock.Any(), "mail:ada", from, to).
		Return(moved, nil)
}

// hers is the span of what ada said lately.
func hers() stream.Span {
	return stream.Span{Who: []stream.Who{{Name: "ada"}},
		Said: []stream.Speaker{stream.Agent}, From: day(60).Add(-oldMail)}
}

// later is a mocked karl whose clock says an hour after the shelf begins,
// and how it writes a place reached then.
func later(t *testing.T) (*mocks, Karl, func(spot) string) {
	t.Helper()
	m, k := mocked(t)
	k.Now = func() time.Time { return day(60) }
	return m, k, func(at spot) string { return got{at, day(60)}.mark() }
}

// byPerson is what a person typed.
func byPerson(text string) *vulturev1.Event {
	return turn(vulturev1.Role_ROLE_USER, text)
}

// took asks for ada's mail and says that it came.
func took(t *testing.T, k Karl) string {
	t.Helper()
	text, slip := Give(t.Context(), k, decoded(t, `{"mail":"ada"}`))
	if len(text) > mailMost {
		t.Errorf("%d bytes", len(text))
	}
	if slip != "" {
		if err := Received(t.Context(), k, slip); err != nil {
			t.Error(err)
		}
	}
	return text
}

// TestLetters gives a reader what is for it, with who said it and when.
//
//	tests: question.sort, question.letters, reader.takes, bag.render
//	behaviour: mail to a name or to all is given, oldest first, and cited
//	ft:id=karl.tool.letters
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-26
func TestLetters(t *testing.T) {
	t.Parallel()
	m, k, at := later(t)
	s := &shelf{}
	one := s.put("bo", "b1", said("done.\n\n$km$Ada$the buffer moved"))
	all := s.put("bo", "b1", byPerson("$km$all$ready"))
	again := s.put("bo", "b1", byPerson("$km$all$ready"))
	other := s.put("bo", "b1", said("$km$bo$a note\n$km$kelp$it grew"))
	gomock.InOrder(m.hears("", news(), news(one, all, again, other))...)
	m.moves("", at(spot{5, 0}), true)
	want(t, took(t, k), mailMost, "3 messages for ada",
		short(one)+" 2031-02-01 14:03 bo «the buffer moved»\n",
		short(all)+" 2031-02-01 14:04 person to all «ready»\n",
		short(again)+" 2031-02-01 14:05 person to all «ready»",
		"!note", "!grew", "!$km$")
}

// TestAntiLetters holds back what only looks like mail.
//
//	tests: question.letters, question.own
//	behaviour: an agent's own, quoted, pasted and relayed marks give none
//	anti-test of: TestLetters
//	ft:id=karl.tool.letters.none
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-26
func TestAntiLetters(t *testing.T) {
	t.Parallel()
	summary := byPerson("$km$ada$words")
	summary.GetTurn().SetKind(vulturev1.TurnKind_TURN_KIND_SUMMARY)
	relayed := &vulturev1.Turn{}
	relayed.SetTexts([]string{"<agent-message>\n$km$ada$words"})
	mid := &vulturev1.Event{}
	mid.SetTurn(relayed)
	s := &shelf{}
	m, k, at := later(t)
	gomock.InOrder(m.hears("", news(), news(
		s.put("ada", "a1", said("$km$all$from herself")),
		s.put("bo", "b1", said("write `$km$ada$words`")),
		s.put("bo", "b1", said("```\n$km$ada$words\n```")),
		s.put("bo", "b1", byPerson("see:\n$km$ada$words")),
		s.put("bo", "b1", summary), s.put("bo", "b1", mid),
		s.put("bo", "b1", call("Bash", `{"c":"$km$ada$words"}`, "1"))))...)
	m.moves("", at(spot{8, 0}), true)
	want(t, took(t, k), mailMost, "no new mail for ada", "!«")
}

// TestOwn knows a reader's own words by all of its name, or its session.
//
//	tests: question.own, reader.takes
//	behaviour: names alike on a line are two agents, and so are sessions
//	ft:id=karl.tool.letters.own
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-26
func TestOwn(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("k", nameMost+4)
	s, q := &shelf{}, &question{}
	named := reader{name: long + "1"}
	alone := reader{session: "0a1b2c3d4e", key: "claude:0a1b2c3d4e"}
	for _, c := range []struct {
		who reader
		e   store.Stored
		own bool
	}{
		{named, s.put(long+"1", "s1", said("x")), true},
		{named, s.put(long+"2", "s2", said("x")), false},
		{named, s.put(long+"1", "s1", byPerson("x")), false},
		{alone, s.put("", "0a1b2c3d4e", said("x")), true},
		{alone, s.put("", "0a1b2c3d4f", said("x")), false},
		{reader{topic: "kelp"}, s.put("bo", "b1", said("x")), false},
	} {
		if got := q.own(c.who, c.e); got != c.own {
			t.Errorf("%+v: own is %v", c.who, got)
		}
	}
	for to, is := range map[string]bool{"0a1b2c3d": true, "0a1b": false,
		"ALL": true, "kelp": false} {
		if _, ok := alone.takes(to); ok != is {
			t.Errorf("mail to %s: %v", to, ok)
		}
	}
}

// TestOnTopic gives a topic's mail to those whose words put them on it.
//
//	tests: question.topics, reader.takes
//	behaviour: the latest a reader said of a topic, by when, says if it is on
//	ft:id=karl.tool.letters.on_topic
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-26
func TestOnTopic(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		said []string
		// late says the last of them was said before the first.
		late bool
		on   bool
	}{
		"never":          {nil, false, false},
		"wrote":          {[]string{"$km$Kelp$how tall?"}, false, true},
		"joined":         {[]string{"$km$#kelp$"}, false, true},
		"another":        {[]string{"$km$moss$"}, false, false},
		"left":           {[]string{"$km$kelp$", "$km$-kelp$"}, false, false},
		"back":           {[]string{"$km$-kelp$", "$km$kelp$hi"}, false, true},
		"joined, late":   {[]string{"$km$-kelp$", "$km$kelp$"}, true, false},
		"left, late":     {[]string{"$km$kelp$", "$km$-kelp$"}, true, true},
		"both in a turn": {[]string{"$km$kelp$\n$km$-kelp$"}, false, false},
	} {
		m, k, at := later(t)
		s := &shelf{}
		var own []store.Stored
		for _, text := range c.said {
			own = append(own, s.put("ada", "a1", said(text)))
		}
		if c.late {
			own[len(own)-1].Time = day(0)
		}
		e := s.put("bo", "b1", said("$km$kelp$it grew"))
		gomock.InOrder(m.hears("", news(own...), news(e))...)
		m.moves("", at(spot{e.ID + 1, 0}), true)
		text := took(t, k)
		if on := strings.Contains(text, " bo on kelp «it grew»"); on !=
			c.on {
			t.Errorf("%s: %s", name, text)
		}
	}
}

// TestParts gives the many messages of one turn a part at a time.
//
//	tests: question.collect, question.sort, spot.String, readSpot
//	behaviour: a place is within a turn, so none of its messages is passed by
//	ft:id=karl.tool.letters.parts
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-26
func TestParts(t *testing.T) {
	t.Parallel()
	m, k, at := later(t)
	s := &shelf{}
	first := s.put("bo", "b1", said("$km$ada$before"))
	var long strings.Builder
	for i := range 20 {
		fmt.Fprintf(&long, "$km$ada$number %d.%s\n$km$moss$no\n", i,
			strings.Repeat(" word", 300))
	}
	turn := s.put("bo", "b1", said(long.String()))
	// Nine of the turn's go with the first. Every other is not for her.
	nine, all := at(spot{2, 18}), at(spot{2, 38})
	gomock.InOrder(append(append(append(
		m.hears("", news(), news(first, turn)), m.moves("", nine, true)),
		append(m.hears(nine, news(), news(turn)), m.moves(nine, all,
			true))...),
		append(m.hears(all, news(), news(turn)), m.moves(all,
			at(spot{3, 0}), true))...)...)
	var got strings.Builder
	for range 3 {
		got.WriteString(took(t, k))
	}
	for i := range 20 {
		if n := strings.Count(got.String(),
			fmt.Sprintf("«number %d.", i)); n != 1 {
			t.Errorf("number %d came %d times", i, n)
		}
	}
	if n := strings.Count(got.String(), "there is more: ask again"); n != 2 {
		t.Errorf("said %d times that there is more", n)
	}
}

// TestTopicRead reads a topic a part at a time, and moves no place.
//
//	tests: question.mail, question.reader, bag.head
//	behaviour: goes on from a spot, which what is read late cannot pass by
//	ft:id=karl.tool.letters.topic_read
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-26
func TestTopicRead(t *testing.T) {
	t.Parallel()
	m, k, _ := later(t)
	s := &shelf{}
	for range lettersMost {
		s.put("bo", "b1", said("$km$kelp$growing"))
	}
	late := s.put("bo", "b1", said("$km$moss$no\n$km$kelp$read late"))
	late.Time = day(0)
	s.events[lettersMost] = late
	some := gomock.Any()
	span := stream.Span{Said: []stream.Speaker{stream.Agent,
		stream.Person}, From: day(60).Add(-firstMail)}
	gomock.InOrder(
		m.recall.EXPECT().Since(some, "km", int64(0), span, batch).
			Return(news(s.events...), nil),
		m.recall.EXPECT().Since(some, "km", late.ID-1, span, batch).
			Return(news(late), nil),
		m.recall.EXPECT().Since(some, "km", int64(0), some, batch).
			Return(news(s.events...), nil),
		m.recall.EXPECT().Since(some, some, some, some, some).
			Return(news(), nil))
	want(t, ask(t, k, `{"mail":"#Kelp"}`), mailMost,
		"10 messages on Kelp", "!read late",
		`there is more: ask for mail "#Kelp@11.1"`)
	want(t, ask(t, k, `{"mail":"#Kelp@11.1"}`), mailMost,
		"1 message on Kelp", "«read late»", "!no»", "!more")
	want(t, ask(t, k, `{"mail":"kelp","from":"2031"}`), mailMost,
		`"kelp@11.1", and the same time`)
	want(t, ask(t, k, `{"mail":"dulse"}`), mailMost,
		"no mail on dulse, and no agent is called that")
}

// TestOneAtATime has a second session of the name ask while the first is
// being given its mail.
//
//	tests: question.deliver, Desk.take, Received
//	behaviour: the second reads the place only once the first has moved it
//	ft:id=karl.tool.letters.one_at_a_time
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=race-safe
//	ft:objective=none
//	added: 2026-12-26
func TestOneAtATime(t *testing.T) {
	t.Parallel()
	m, k, at := later(t)
	k.Desk = &Desk{keep: time.Minute}
	e := (&shelf{}).put("bo", "b1", said("$km$ada$the buffer moved"))
	read, first, second := at(spot{2, 0}), make(chan string), make(chan string)
	some := gomock.Any()
	// Each reads her topics first, which may be at any time.
	m.recall.EXPECT().Since(some, "km", int64(0), hers(), batch).Times(2).
		Return(news(), nil)
	gomock.InOrder(
		m.store.EXPECT().Mark(some, "mail:ada").Return("", nil),
		m.recall.EXPECT().Since(some, "km", int64(0), some, batch).
			Return(news(e), nil),
		m.moves("", read, true),
		m.store.EXPECT().Mark(some, "mail:ada").Return(read, nil),
		m.recall.EXPECT().Since(some, "km", int64(1), some, batch).
			Return(recall.News{Last: 1}, nil),
		m.moves(read, read, true))
	text, slip := Give(t.Context(), k, decoded(t, `{"mail":"ada"}`))
	want(t, text, mailMost, "«the buffer moved»")
	go func() {
		// The mock ends this at once when it is asked out of order.
		defer close(second)
		second <- took(t, k)
	}()
	go func() {
		// The second has time to go wrong in.
		time.Sleep(20 * time.Millisecond)
		if err := Received(t.Context(), k, slip); err != nil {
			t.Error(err)
		}
		close(first)
	}()
	<-first
	want(t, <-second, mailMost, "no new mail for ada")
}

// TestAntiOneAtATime has the first go away without a word, and turn up late.
//
//	tests: question.deliver, Desk.take, Received
//	behaviour: mail not said to have come is given again, and is not an error
//	anti-test of: TestOneAtATime
//	ft:id=karl.tool.letters.lost
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=race-safe
//	ft:objective=none
//	added: 2026-12-26
func TestAntiOneAtATime(t *testing.T) {
	t.Parallel()
	m, k, at := later(t)
	k.Desk = &Desk{keep: time.Millisecond}
	e := (&shelf{}).put("bo", "b1", said("$km$ada$the buffer moved"))
	read := at(spot{2, 0})
	gomock.InOrder(append(append(m.hears("", news(), news(e)),
		append(m.hears("", news(), news(e)), m.moves("", read, true))...),
		m.moves("", read, false))...)
	_, lost := Give(t.Context(), k, decoded(t, `{"mail":"ada"}`))
	want(t, took(t, k), mailMost, "«the buffer moved»")
	if err := Received(t.Context(), k, lost); err != nil {
		t.Error(err)
	}
}
