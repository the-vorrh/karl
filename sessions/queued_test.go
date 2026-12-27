// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"slices"
	"testing"
	"time"

	"github.com/the-vorrh/karl/stream"
)

// TestAMessageDeliveredMidTurnIsATurn gives its words, dated when typed,
// with no role or kind.
//
//	tests: Source
//	behaviour: gives a queued message delivered mid-turn as a turn
//	ft:id=karl.sessions.queued.a_message_delivered_mid_turn_is_a_turn
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestAMessageDeliveredMidTurnIsATurn(t *testing.T) {
	t.Parallel()
	body, _ := prose(t)
	queued := join(body, queueLine(t, enqueue, aside, ""),
		queueLine(t, remove, aside, absorbed))
	got := turns(claudeSession(t, queued).items(t))
	if len(got) != 3 {
		t.Fatalf("%d turns", len(got))
	}
	last, turn := got[2], got[2].Event.GetTurn()
	if turn.HasRole() || turn.HasKind() ||
		!slices.Equal(turn.GetTexts(), []string{aside}) {
		t.Errorf("got %v", turn)
	}
	if !last.Time.Equal(typedAt) || !turn.GetTime().AsTime().
		Equal(typedAt) || turn.GetCite().GetSession() != sessionID ||
		turn.GetCite().GetLine() == 0 {
		t.Errorf("at %v, cited %v", last.Time, turn.GetCite())
	}
}

// unsent is each way a queued message is never said, as the operations
// after it is enqueued.
var unsent = map[string][][2]string{
	"waiting":     nil,
	"popped back": {{popAll, ""}},
	"removed":     {{remove, "made-up reason"}},
}

// TestAWithdrawnMessageIsNotGiven adds nothing for each way out of the
// queue but delivery.
//
//	tests: Source
//	behaviour: gives no turn for a queued message never delivered
//	anti-test of: TestAMessageDeliveredMidTurnIsATurn
//	ft:id=karl.sessions.queued.a_withdrawn_message_is_not_given
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestAWithdrawnMessageIsNotGiven(t *testing.T) {
	t.Parallel()
	body, _ := prose(t)
	for name, then := range unsent {
		lines := [][]byte{body, queueLine(t, enqueue, aside, "")}
		for _, each := range then {
			lines = append(lines, queueLine(t, each[0], aside, each[1]))
		}
		got := turns(claudeSession(t, join(lines...)).items(t))
		if len(got) != 2 {
			t.Errorf("%s: %d turns", name, len(got))
		}
	}
}

// TestASentMessageComesOnceAsItself dequeues a message, which vulture then
// gives as a turn, and nothing is added or changed.
//
//	tests: Source
//	behaviour: adds nothing for a dequeued message
//	ft:id=karl.sessions.queued.a_sent_message_comes_once_as_itself
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAMessageDeliveredMidTurnIsATurn
//	added: 2026-12-22
func TestASentMessageComesOnceAsItself(t *testing.T) {
	t.Parallel()
	body, said := prose(t)
	queued := join(queueLine(t, enqueue, said, ""),
		queueLine(t, "dequeue", "", ""), body)
	from := claudeSession(t, queued)
	got := turns(from.items(t))
	if len(got) != 2 || got[0].Time.Equal(typedAt) {
		t.Fatalf("got %v", got)
	}
	plain := turns(claudeSession(t, body).items(t))
	if got[0].Key != plain[0].Key {
		t.Error("queueing renamed the turn")
	}
}

// TestADeliveredMessageDatesNoLaterOne sends a message as a turn, then has
// the same words delivered mid-turn an hour later.
//
//	tests: Source
//	behaviour: dates a later delivery by its own queue line
//	ft:id=karl.sessions.queued.a_delivered_message_dates_no_later_one
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestASentMessageComesOnceAsItself
//	added: 2026-12-22
func TestADeliveredMessageDatesNoLaterOne(t *testing.T) {
	t.Parallel()
	body, said := prose(t)
	after := typedAt.Add(time.Hour)
	queued := join(queueLine(t, enqueue, said, ""),
		queueLine(t, "dequeue", "", ""), body,
		queueLineAt(t, after, remove, said, absorbed))
	got := turns(claudeSession(t, queued).items(t))
	if len(got) != 3 || !got[2].Time.Equal(after) {
		t.Fatalf("got %v", got)
	}
}

// TestAQueuedKeyIsTheSameInAFork names a delivered message by when it was
// taken and what it says.
//
//	tests: Source
//	behaviour: keys a delivered message alike in a fork
//	ft:id=karl.sessions.queued.a_queued_key_is_the_same_in_a_fork
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestAQueuedKeyIsTheSameInAFork(t *testing.T) {
	t.Parallel()
	last := func(items []stream.Item) string {
		return items[len(items)-1].Key
	}
	body, _ := prose(t)
	queued := join(body, queueLine(t, enqueue, aside, ""),
		queueLine(t, remove, aside, absorbed))
	source := claudeSession(t, queued).items(t)
	fork := transcript{}.open(t, "made-up-fork", queued).items(t)
	if last(source) != last(fork) {
		t.Error("the fork names it apart")
	}
}

// TestTwoQueuedMessagesHaveTwoKeys tells apart two delivered messages by
// their words.
//
//	tests: Source
//	behaviour: keys two delivered messages apart
//	anti-test of: TestAQueuedKeyIsTheSameInAFork
//	ft:id=karl.sessions.queued.two_messages_two_keys
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestTwoQueuedMessagesHaveTwoKeys(t *testing.T) {
	t.Parallel()
	body, _ := prose(t)
	lines := [][]byte{body}
	for _, words := range []string{aside, aside + " too"} {
		lines = append(lines, queueLine(t, enqueue, words, ""),
			queueLine(t, remove, words, absorbed))
	}
	got := claudeSession(t, join(lines...)).items(t)
	if got[len(got)-1].Key == got[len(got)-2].Key {
		t.Error("two messages share a key")
	}
}

// TestPoppingAllForgetsWhatWaited empties the queue, so that a delivery of
// the same words later is dated by its own line.
//
//	tests: Source
//	behaviour: forgets every waiting message when all are popped
//	ft:id=karl.sessions.queued.popping_all_forgets_what_waited
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestPoppingAllForgetsWhatWaited(t *testing.T) {
	t.Parallel()
	body, _ := prose(t)
	after := typedAt.Add(time.Hour)
	lines := join(body, queueLine(t, enqueue, aside, ""),
		queueLine(t, popAll, "other words", ""),
		queueLineAt(t, after, remove, aside, absorbed))
	got := turns(claudeSession(t, lines).items(t))
	if len(got) != 3 || !got[2].Time.Equal(after) {
		t.Fatalf("got %v", got)
	}
}
