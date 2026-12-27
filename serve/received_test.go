// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/serve"
	"go.uber.org/mock/gomock"
)

// TestReceived takes an answer's receipt there and back.
//
//	tests: Client.Received, Server.received, Given
//	behaviour: the answerer is told of a receipt only when it is given back
//	ft:id=karl.serve.received
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=race-safe
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-26
func TestReceived(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	some := gomock.Any()
	r.answerer.EXPECT().Answer(some, some, some, some).
		Return(serve.Given{Text: "mail", Receipt: "slip"}, nil)
	r.start()
	r.rest()
	got := r.ask(`{}`)
	if got.Answer != "mail" || got.Receipt != "slip" {
		t.Fatalf("got %+v", got)
	}
	gomock.InOrder(
		r.answerer.EXPECT().Received(some, gomock.Not(gomock.Nil()),
			"slip"),
		r.answerer.EXPECT().Received(some, some, "odd").
			Return(errors.New("no receipt of mine")))
	if err := r.client.Received(t.Context(), got.Receipt); err != nil {
		t.Error(err)
	}
	if err := r.client.Received(t.Context(), ""); err != nil {
		t.Errorf("no receipt: %v", err)
	}
	for receipt, says := range map[string]string{
		"odd":                     "no receipt of mine",
		strings.Repeat("a", 5000): "cannot be read",
	} {
		err := r.client.Received(t.Context(), receipt)
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%.9s: %v", receipt, err)
		}
	}
}
