package tool

import (
	"cmp"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/the-vorrh/karl/mail"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

const (
	// mailMost is the most bytes of mail given at a time, and letterMost
	// the most of one message, whose cite gives the rest.
	mailMost   = 4000
	letterMost = 900
	// lettersMost is how many are given at a time.
	lettersMost = 10
	// batch is how many events that may hold mail are read at a time.
	batch = 200
	// firstMail is how far back a reader's first look goes, and lateMail
	// how long after it happened something may still come in.
	firstMail = 24 * time.Hour
	lateMail  = 24 * time.Hour
	// oldMail is how old a message is before it is history, to be looked
	// for and not delivered. It is also how long a reader stays on a topic
	// it says nothing to.
	oldMail = 14 * 24 * time.Hour
	// sessionLeast is how much of a session's id is an address.
	sessionLeast = 8
	// markPrefix names where a reader has got to, among the store's marks.
	markPrefix = "mail:"
)

// reader is whose mail is asked for, or a topic that is being read.
type reader struct {
	// name is what it is called, or empty for a session with no name.
	name string
	// session is the id its harness gave it, when asked for by session,
	// and key the session's own.
	session, key string
	// topic is the one being read, by whoever asks.
	topic string
	// on are the topics it is on, in small letters.
	on map[string]bool
	// names are what the agents karl knows are called.
	names []string
}

// place names its mark.
func (r reader) place() string {
	return markPrefix + cmp.Or(r.name, "session:"+r.session)
}

// shown is what it is called on a line.
func (r reader) shown() string {
	return label(cmp.Or(r.topic, r.name, r.session), nameMost)
}

// self is who it is as a span has it.
func (r reader) self() stream.Who {
	if r.name != "" {
		return stream.Who{Name: r.name}
	}
	return stream.Who{Session: r.key}
}

// takes reports whether a message to a name is for this reader, and how that
// is said when it is for others too.
func (r reader) takes(to string) (how string, ok bool) {
	switch {
	case r.topic != "":
		return "", strings.EqualFold(to, r.topic)
	case strings.EqualFold(to, mail.Everyone):
		return " to all", true
	case r.name != "" && strings.EqualFold(to, r.name),
		len(to) >= sessionLeast && strings.HasPrefix(r.session, to):
		return "", true
	}
	return " on " + label(to, nameMost), r.on[strings.ToLower(to)]
}

// spot is where the next message is looked for: the event, and how many of
// the messages in it are done with. One turn may hold more than are given
// at a time.
type spot struct {
	id   int64
	part int
}

// String writes it, as 1234.5.
func (s spot) String() string {
	return strconv.FormatInt(s.id, 10) + "." + strconv.Itoa(s.part)
}

// readSpot reads one.
func readSpot(text string) (spot, bool) {
	id, part, _ := strings.Cut(text, ".")
	n, err := strconv.ParseInt(id, 10, 64)
	done, bad := strconv.Atoi(part)
	return spot{n, done}, err == nil && bad == nil && n >= 0 && done >= 0
}

// got is how far a reader has got, and when it last looked.
type got struct {
	spot
	at time.Time
}

// readGot reads a mark. One that cannot be read is as none.
func readGot(mark string) got {
	where, at, _ := strings.Cut(mark, " ")
	next, ok := readSpot(where)
	when, err := time.Parse(time.RFC3339, at)
	if !ok || err != nil {
		return got{}
	}
	return got{next, when}
}

// mark writes it.
func (g got) mark() string {
	return g.String() + " " + g.at.UTC().Format(time.RFC3339)
}

// since is the start of the span it looks in next: a day before the last
// look, since what an outage held up comes in late, and not far back.
func (g got) since(now time.Time) time.Time {
	if g.at.IsZero() {
		return now.Add(-firstMail)
	}
	from, least := g.at.Add(-lateMail), now.Add(-oldMail)
	if from.Before(least) {
		return least
	}
	return from
}

// now is the time.
func (q *question) now() time.Time {
	if q.karl.Now != nil {
		return q.karl.Now()
	}
	return time.Now()
}

// receipt is what an asker gives back once it has handed mail on: whose it
// was, where that reader had got to, and where it has now.
type receipt struct {
	Place string `json:"place"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// mail gives a reader the messages it has not been given. A topic, or any
// mail with a time, is only looked at, and no reader's place is moved.
func (q *question) mail(ctx context.Context) (string, error) {
	asked, page, paged := strings.Cut(q.req.Mail, "@")
	next, ok := readSpot(page)
	if paged && !ok {
		return "", refuse("no such part: use the one karl gave")
	}
	who, err := q.reader(ctx, asked)
	if err != nil {
		return "", err
	}
	span := q.span
	span.Said = []stream.Speaker{stream.Agent, stream.Person}
	if who.topic == "" && !q.timed() && !paged {
		return q.deliver(ctx, who, span)
	}
	if !q.timed() {
		span.From = q.now().Add(-firstMail)
	}
	b, err := q.collect(ctx, who, next, span)
	if err != nil {
		return "", err
	}
	tail := ""
	if b.more {
		tail = "there is more: ask for mail " +
			quoted(asked+"@"+b.next.String())
		if q.timed() {
			tail += ", and the same time"
		}
	}
	return b.render(q, who, tail), nil
}

// deliver gives a reader its new mail, with a receipt. Its place is moved
// when that comes back, so that what is lost on the way is given again.
func (q *question) deliver(
	ctx context.Context, who reader, span stream.Span,
) (string, error) {
	held, err := q.karl.Desk.take(ctx, who.place())
	if err != nil {
		return "", err
	}
	mark, err := q.karl.Store.Mark(ctx, who.place())
	if err != nil {
		held.free()
		return "", err
	}
	from := readGot(mark)
	span.From = from.since(q.now())
	b, err := q.collect(ctx, who, from.spot, span)
	if err != nil {
		held.free()
		return "", err
	}
	slip := receipt{who.place(), mark, got{b.next, q.now()}.mark()}
	if len(b.letters) == 0 {
		// Nothing can be lost. A place not moved is looked from again.
		_, _ = q.karl.Store.MoveMark(ctx, slip.Place, slip.From,
			slip.To)
		held.free()
		return b.render(q, who, ""), nil
	}
	written, err := json.Marshal(slip)
	if err != nil {
		held.free()
		return "", err
	}
	q.receipt = string(written)
	held.await(q.receipt)
	tail := ""
	if b.more {
		tail = "there is more: ask again"
	}
	return b.render(q, who, tail), nil
}

// Received moves a reader's place past mail whose receipt has come back. If
// it has moved since, someone else was given that mail and said so, and it
// is left where it is.
func Received(ctx context.Context, karl Karl, slip string) error {
	var r receipt
	err := json.Unmarshal([]byte(slip), &r)
	if err != nil || !strings.HasPrefix(r.Place, markPrefix) ||
		readGot(r.To) == (got{}) {
		return refuse("that is no receipt of karl's")
	}
	_, err = karl.Store.MoveMark(ctx, r.Place, r.From, r.To)
	karl.Desk.returned(r.Place, slip)
	return err
}

// reader reads whose mail is asked for: a name, a session's id, or else a
// topic, which can be anything.
func (q *question) reader(
	ctx context.Context, asked string,
) (reader, error) {
	named, err := q.karl.Store.Names(ctx)
	if err != nil {
		return reader{}, err
	}
	asked = strings.TrimPrefix(asked, "#")
	who := reader{names: nameList(named)}
	if name, ok := calls(asked, who.names); ok {
		who.name = name
	} else if who.key, err = q.identified(ctx, asked); err != nil {
		return who, err
	} else if who.key != "" {
		_, who.session, _ = strings.Cut(who.key, ":")
		who.name = q.karl.Recall.NameOf(who.key)
	} else if !mail.Named(asked) {
		return who, refuse("mail is your name, or a topic: letters, " +
			"digits and -_.:/")
	} else {
		who.topic = asked
		return who, nil
	}
	who.on, err = q.topics(ctx, who)
	return who, err
}

// topics are those a reader is on: what it wrote to and has not since left,
// going by when it said so and not by when karl read it. Nobody's name is
// one, though there may have been none so called before.
func (q *question) topics(
	ctx context.Context, who reader,
) (map[string]bool, error) {
	on, said := map[string]bool{}, map[string]time.Time{}
	span := stream.Span{Who: []stream.Who{who.self()},
		Said: []stream.Speaker{stream.Agent},
		From: q.now().Add(-oldMail)}
	_, err := q.reach(ctx, 0, span, func(s store.Stored) bool {
		_, letters := q.letters(s)
		for _, one := range letters {
			to := strings.ToLower(one.To)
			if !s.Time.Before(said[to]) {
				on[to], said[to] = !one.Leaves, s.Time
			}
		}
		return true
	})
	for _, name := range who.names {
		delete(on, strings.ToLower(name))
	}
	return on, err
}

// reach shows do every event of a span that may hold mail and was stored
// after one, in order, until do says to stop. When it did not, it gives the
// last event that there was.
func (q *question) reach(
	ctx context.Context, after int64, span stream.Span,
	do func(store.Stored) bool,
) (last int64, err error) {
	for {
		news, err := q.karl.Recall.Since(ctx, mail.Word, after, span,
			batch)
		if err != nil {
			return 0, err
		}
		for _, s := range news.Events {
			if !do(s) {
				return 0, nil
			}
		}
		if after = news.Last; !news.More {
			return after, nil
		}
	}
}

// bag is mail being collected.
type bag struct {
	// letters are a line each.
	letters []entry
	// next is where to go on from, and more says there is mail there.
	next spot
	more bool
}

// collect fills a bag from a spot on, until it is full.
func (q *question) collect(
	ctx context.Context, who reader, from spot, span stream.Span,
) (*bag, error) {
	b := &bag{}
	last, err := q.reach(ctx, max(from.id-1, 0), span,
		func(s store.Stored) bool {
			part := 0
			if s.ID == from.id {
				part = from.part
			}
			return q.sort(b, who, s, part)
		})
	if !b.more {
		b.next = spot{id: last + 1}
	}
	return b, err
}

// sort puts those of an event's messages that are the reader's in the bag,
// from one on, and reports whether they went in. Two messages are told
// apart by where they were said, so what is said twice is given twice.
func (q *question) sort(b *bag, who reader, s store.Stored, from int) bool {
	sender, letters := q.letters(s)
	if q.own(who, s) {
		return true
	}
	for i := from; i < len(letters); i++ {
		one := letters[i]
		how, ok := who.takes(one.To)
		if !ok || one.Text == "" {
			continue
		}
		if len(b.letters) == lettersMost {
			b.more, b.next = true, spot{s.ID, i}
			return false
		}
		b.letters = append(b.letters, entry{
			head: strings.Join([]string{short(s), q.date(s.Time),
				sender}, " ") + how,
			note: label(one.Text, letterMost)})
	}
	return true
}

// own reports whether a reader said an event itself. A topic is read whole.
func (q *question) own(who reader, s store.Stored) bool {
	if who.topic != "" || q.from(s) != stream.Agent {
		return false
	}
	h := q.holder(s)
	if who.name != "" {
		return h.Name == who.name
	}
	return h.Session.Key == who.key
}

// letters are the messages in an event, and who they are from. An agent's
// are in its own turns, and not in what was sent to it.
func (q *question) letters(s store.Stored) (string, []mail.Letter) {
	text := strings.Join(s.Event.GetTurn().GetTexts(), "\n")
	switch q.from(s) {
	case stream.Person:
		return q.person(), mail.Person(text)
	case stream.Agent:
		if s.Event.GetTurn().GetRole() ==
			vulturev1.Role_ROLE_ASSISTANT {
			return who(q.holder(s)), mail.Agent(text)
		}
	}
	return "", nil
}

// render writes the mail. A message that does not fit is shortened, and its
// cite gives the rest.
func (b *bag) render(q *question, who reader, tail string) string {
	out := []string{b.head(q, who)}
	room := mailMost - len(out[0]) - len(tail) - 2
	for _, e := range b.letters {
		room -= len(e.head) + len(" «»\n")
	}
	each := max(room/max(len(b.letters), 1), snippetLeast)
	for _, e := range b.letters {
		out = append(out, e.head+" «"+label(e.note, each)+"»")
	}
	if tail != "" {
		out = append(out, tail)
	}
	return strings.Join(out, "\n")
}

// head says how much there is. A topic nobody wrote to may be a name
// misspelled, so it says that no one is called that.
func (b *bag) head(q *question, who reader) string {
	n := len(b.letters)
	switch {
	case n > 0 && who.topic != "":
		return plural(n, "message", "messages") + " on " + who.shown() +
			", oldest first"
	case n > 0:
		return plural(n, "message", "messages") + " for " +
			who.shown() + ", oldest first. pull a cite for what " +
			"led to it"
	case who.topic != "":
		return "no mail on " + who.shown() + ", and no agent is " +
			"called that"
	case q.timed():
		return "no mail for " + who.shown() + " then"
	}
	return "no new mail for " + who.shown()
}

// HasMail reports whether an answer gives an agent mail of its own. What is
// on a topic is not, since a reader of one keeps no place and would be given
// it again each time.
func HasMail(answer string) bool {
	head, _, more := strings.Cut(answer, "\n")
	said := strings.Fields(head)
	return more && len(said) > 2 && said[2] == "for"
}
