// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/recall"
	"go.uber.org/mock/gomock"
)

// moves are a request of each sort, and the name it is timed under.
var moves = map[string]string{
	`{"find":"schema"}`:         "tool.find",
	`{"who":["ada"]}`:           "tool.latest",
	`{"find":"  ","who":["a"]}`: "tool.latest",
	`{"file":"go.mod"}`:         "tool.file",
	`{"pull":"#zz"}`:            "tool.pull",
	`{"pull":"claude:a1"}`:      "tool.pull",
}

// TestTimed asks one request of each move and reads what was told of it: a
// failure, but not a refusal, the bytes answered, and the whole request.
//
//	tests: timed, move, Answer
//	behaviour: every move is timed, with its bytes and what was asked
//	ft:id=karl.tool.measure.timed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestTimed(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	any := gomock.Any()
	m.recall.EXPECT().Find(any, any, any, any).AnyTimes().
		Return(recall.Answer{}, nil)
	m.recall.EXPECT().Naming(any, any, any, any).AnyTimes().
		Return(recall.Naming{}, nil)
	m.store.EXPECT().Span(any, any, any).AnyTimes().Return(nil, errDown)
	for request, name := range moves {
		var got []measure.Story
		always := map[string]time.Duration{name: 0}
		g := measure.New(measure.Config{Limits: always,
			Keep: func(s measure.Story) { got = append(got, s) }})
		ctx := measure.With(context.Background(), g)
		answer := Answer(ctx, k, decoded(t, request))
		if len(got) != 1 || got[0].Name != name ||
			got[0].Counts["answered"] != int64(len(answer)) ||
			!strings.HasPrefix(got[0].Notes["asked"], "{") {
			t.Errorf("%s: told %+v", request, got)
			continue
		}
		failed := strings.HasPrefix(answer, "karl failed")
		if got[0].Failed != failed {
			t.Errorf("%s: %q failed %v", request, answer, got[0].Failed)
		}
	}
}
