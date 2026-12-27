package sessions

import (
	"slices"
	"time"

	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// The queue operations Claude Code writes, and the one reason for removing
// a message that says it was delivered.
const (
	enqueue  = "enqueue"
	popAll   = "popAll"
	remove   = "remove"
	absorbed = "absorbed_mid_turn"
)

// message is one still in the queue.
type message struct {
	text  string
	typed time.Time
}

// queue is the messages waiting, oldest first.
type queue struct{ waiting []message }

// pull removes the oldest waiting message with these words.
func (of *queue) pull(text string) (message, bool) {
	at := slices.IndexFunc(of.waiting, func(each message) bool {
		return each.text == text
	})
	if at < 0 {
		return message{}, false
	}
	pulled := of.waiting[at]
	of.waiting = slices.Delete(of.waiting, at, at+1)
	return pulled, true
}

// delivered drops a waiting message that has come through as a turn.
func (of *queue) delivered(turn *vulturev1.Turn) {
	if turn.GetRole() == vulturev1.Role_ROLE_USER {
		for _, text := range turn.GetTexts() {
			of.pull(text)
		}
	}
}

// queued follows the queue, and gives a turn for a message delivered in the
// middle of the agent's work. No other event carries one.
func (to *chooser) queued(of *vulture.Queued, line int64) []stream.Item {
	written, _ := time.Parse(time.RFC3339Nano, of.Written())
	switch of.Operation() {
	case enqueue:
		to.waiting.waiting = append(to.waiting.waiting,
			message{text: of.Content(), typed: written.UTC()})
	case popAll:
		if _, ok := to.waiting.pull(of.Content()); !ok {
			to.waiting.waiting = nil
		}
	case remove:
		sent, ok := to.waiting.pull(of.Content())
		if !ok {
			sent = message{typed: written.UTC()}
		}
		if of.Reason() == absorbed {
			return to.midTurn(of, line, sent.typed)
		}
	}
	return nil
}

// midTurn gives a delivered message as a turn with its words, dated when it
// was typed, with no role or kind: vulture does not say who sent it.
func (to *chooser) midTurn(of *vulture.Queued, line int64,
	typed time.Time) []stream.Item {
	cite := new(vulturev1.Cite)
	cite.SetSession(to.session)
	cite.SetLine(line)
	turn := new(vulturev1.Turn)
	turn.SetCite(cite)
	turn.SetTime(timestamppb.New(typed))
	if of.Content() != "" {
		turn.SetTexts([]string{of.Content()})
	}
	event := new(vulturev1.Event)
	event.SetTurn(turn)
	return to.item(to.queuedKey(of.Written(), event), typed, event)
}
