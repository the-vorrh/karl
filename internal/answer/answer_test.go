// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package answer_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/answer"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/serve/servemock"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/karl/tool"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"github.com/uber-go/tally/v4"
	"go.uber.org/mock/gomock"
)

// said is one thing someone said, as recall finds it.
func said(n int, text string) recall.Found {
	role := vulturev1.Role_ROLE_ASSISTANT
	kind := vulturev1.TurnKind_TURN_KIND_PLAIN
	event := vulturev1.Event_builder{Turn: vulturev1.Turn_builder{
		Role: &role, Kind: &kind, Texts: []string{text},
	}.Build()}.Build()
	session := stream.Session{Key: "made-up", Platform: "claude"}
	stored := store.Stored{ID: int64(n), Ref: fmt.Sprintf("%032d", n),
		Time: time.Date(2001, 2, n, 0, 0, 0, 0, time.UTC), Event: event,
		Held: []store.Held{{Name: "ada", Session: session}}}
	return recall.Found{Stored: stored, Matches: 1,
		Matched: []string{"quokka"}}
}

// holding is a karl whose every find gives these.
func holding(t *testing.T, found ...recall.Found) serve.Karl {
	karl := servemock.NewMockKarl(gomock.NewController(t))
	any := gomock.Any()
	got := recall.Answer{Found: found, Total: len(found),
		Moments: len(found)}
	karl.EXPECT().Find(any, any, any, any).AnyTimes().Return(got, nil)
	karl.EXPECT().Over(any, any, any).AnyTimes().Return(got, nil)
	return karl
}

// ask puts one request to a karl, as far behind as given.
func ask(
	t *testing.T, karl serve.Karl, request string, as serve.Currency,
) string {
	t.Helper()
	got, err := answer.Answerer{Zone: time.UTC}.Answer(
		t.Context(), karl, []byte(request), as)
	if err != nil {
		t.Fatal(err)
	}
	return got.Text
}

// TestReadTakesEveryField reads a request that sets each of the tool's.
//
//	tests: Read
//	behaviour: reads every field the tool declares
//	ft:id=karl.internal.answer.read
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestReadTakesEveryField(t *testing.T) {
	t.Parallel()
	got, err := answer.Read([]byte(`{"find":"a","who":["b"],"from":"c",
		"to":"d","by":"agent","all":true,"pull":"e","around":2,
		"file":"f","tool":"g"}`))
	want := tool.Request{Find: "a", Who: []string{"b"}, From: "c", To: "d",
		By: "agent", All: true, Pull: "e", Around: 2, File: "f", Tool: "g"}
	if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// TestReadRefuses gives what is not a request.
//
//	tests: Read, Answerer.Answer
//	behaviour: refuses a request it cannot read, naming what is wrong
//	anti-test of: TestReadTakesEveryField
//	ft:id=karl.internal.answer.refuses
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestReadRefuses(t *testing.T) {
	t.Parallel()
	for request, want := range map[string]string{
		`[]`: "not one JSON object", `null`: "not one JSON object",
		`{`: "not one JSON object", `{} {}`: "not one JSON object",
		`{"wat":1}`:      `unknown field "wat": the fields are find, who`,
		`{"Find":"x"}`:   `unknown field "Find"`,
		`{"around":"x"}`: `the field "around" cannot be a string`,
		`{"who":"ada"}`:  `the field "who" cannot be a string`,
	} {
		_, err := answer.Answerer{}.Answer(
			t.Context(), nil, []byte(request), serve.Currency{})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s gave %v", request, err)
		}
	}
}

// TestAnswerIsTheTools finds something, which tool times as the move it is.
//
//	tests: Answerer.Answer
//	behaviour: gives the tool's answer, timed as the move it was
//	ft:id=karl.internal.answer.answer
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestReadRefuses
//	added: 2026-12-23
func TestAnswerIsTheTools(t *testing.T) {
	t.Parallel()
	karl := holding(t, said(1, "the quokka decided"))
	scope := tally.NewTestScope("", nil)
	g := measure.New(measure.Config{Scope: scope})
	for request, move := range map[string]string{
		`{"find":"quokka"}`: "tool.find",
		`{"to":"2001"}`:     "tool.latest",
		`{"from":"2001"}`:   "tool.over",
	} {
		ctx, m := measure.Begin(measure.With(t.Context(), g), "asked")
		got, err := answer.Answerer{Zone: time.UTC}.Answer(
			ctx, karl, []byte(request), serve.Currency{})
		m.End(&err)
		if err != nil || !strings.Contains(got.Text, "ada «the quokka") {
			t.Fatalf("%s gave %q, %v", request, got, err)
		}
		name := move + "+"
		if _, ok := scope.Snapshot().Histograms()[name]; !ok {
			t.Errorf("%s was not timed as %s", request, move)
		}
	}
}

// TestBehindIsSaid asks a karl that is held back in each way.
//
//	tests: Answerer.Answer
//	behaviour: adds one short line for what bears on the answer
//	ft:id=karl.internal.answer.behind
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestBehindIsSaid(t *testing.T) {
	t.Parallel()
	karl := holding(t)
	for cause, want := range map[serve.Cause]string{
		serve.Loading: "none\nkarl is still loading; this may be incomplete",
		serve.Waiting: "none\nkarl has read all up to 2001-02-03 " +
			"04:05; 2 sessions have newer lines",
		serve.Disk: "none\nkarl is behind: the disk is nearly full",
		serve.Index: "none\nkarl is behind: its index is not up to " +
			"date",
		serve.Failing: "none", "": "none",
	} {
		as := serve.Currency{Cause: cause, Waiting: 2, Current: read}
		got := ask(t, karl, `{"find":"quokka"}`, as)
		if got != want || len(got) > 80 {
			t.Errorf("%q: got %q of %d bytes", cause, got, len(got))
		}
	}
	one := serve.Currency{Cause: serve.Waiting, Waiting: 1, Current: read}
	got := ask(t, karl, `{"find":"quokka"}`, one)
	if !strings.HasSuffix(got, "; 1 session has newer lines") {
		t.Errorf("got %q", got)
	}
}

// TestAnOldTimeIsNotInDoubt asks, with newer lines waiting, of a time long
// before them, and of one that is not.
//
//	tests: Answerer.Answer, Request.Before
//	behaviour: says nothing of newer lines where they cannot matter
//	anti-test of: TestBehindIsSaid
//	ft:id=karl.internal.answer.old
//	ft:role=regression
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestAnOldTimeIsNotInDoubt(t *testing.T) {
	t.Parallel()
	karl := holding(t)
	for request, doubted := range map[string]bool{
		`{"find":"quokka","to":"2001-01"}`:    false,
		`{"find":"quokka","to":"2001-02-03"}`: true,
		`{"find":"quokka"}`:                   true,
	} {
		for cause, says := range map[serve.Cause]bool{
			serve.Waiting: doubted, serve.Loading: true,
		} {
			as := serve.Currency{Cause: cause, Waiting: 2, Current: read}
			got := ask(t, karl, request, as)
			if strings.Contains(got, "\nkarl ") != says {
				t.Errorf("%s, %s: %q", request, cause, got)
			}
		}
	}
}

// read is when karl last had everything, in a made up year.
var read = time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)

// full is a karl whose answer fills a listing to its ceiling.
func full(t *testing.T) serve.Karl {
	var found []recall.Found
	for n := range 5 {
		long := strings.Repeat("a quokka and ünïcode words ", 40)
		found = append(found, said(n+1, long))
	}
	return holding(t, found...)
}

// TestTheLineFitsTheCeiling is behind with a listing that is already full.
//
//	tests: Answerer.Answer
//	behaviour: makes room in the quoted words and keeps every cite
//	ft:id=karl.internal.answer.fits
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestTheLineFitsTheCeiling(t *testing.T) {
	t.Parallel()
	karl := full(t)
	alone := ask(t, karl, `{"find":"quokka"}`, serve.Currency{})
	if len(alone) < 1150 || len(alone) > 1200 {
		t.Fatalf("the answer alone is %d bytes", len(alone))
	}
	as := serve.Currency{Cause: serve.Loading}
	got := ask(t, karl, `{"find":"quokka"}`, as)
	lines := strings.Split(got, "\n")
	if len(got) > 1200 || len(lines) != 6 ||
		!strings.HasPrefix(lines[5], "karl is still loading") {
		t.Fatalf("got %d bytes: %s", len(got), got)
	}
	for i, line := range strings.Split(alone, "\n") {
		head, _, _ := strings.Cut(line, "«")
		if !strings.HasPrefix(lines[i], head) ||
			!strings.HasSuffix(lines[i], "»") {
			t.Errorf("line %d became %q", i, lines[i])
		}
	}
}

// TestAPullIsLeftAsItIs pulls an event while karl is behind, and then what
// is not there.
//
//	tests: Answerer.Answer
//	behaviour: adds nothing to a pull that found what was asked for
//	anti-test of: TestBehindIsSaid
//	ft:id=karl.internal.answer.pull
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAPullIsLeftAsItIs(t *testing.T) {
	t.Parallel()
	karl := servemock.NewMockKarl(gomock.NewController(t))
	any := gomock.Any()
	one := said(1, "the quokka decided").Stored
	karl.EXPECT().Refs(any, "00", any).Return([]store.Stored{one}, nil)
	karl.EXPECT().Refs(any, "ff", any).Return(nil, nil)
	as := serve.Currency{Cause: serve.Loading}
	got := ask(t, karl, `{"pull":"#00"}`, as)
	if strings.Contains(got, "loading") || !strings.Contains(got, "quokka") {
		t.Errorf("a pull gave %q", got)
	}
	none := ask(t, karl, `{"pull":"#ff"}`, as)
	if !strings.HasSuffix(none, "\nkarl is still loading; this may be "+
		"incomplete") || len(none) > 200 {
		t.Errorf("a pull of nothing gave %q", none)
	}
}

// TestAWordlessFailureIsKarls has the store fail while answering.
//
//	tests: Answerer.Answer
//	behaviour: passes on the tool's line for a failure
//	ft:id=karl.internal.answer.failure
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestAWordlessFailureIsKarls(t *testing.T) {
	t.Parallel()
	karl := servemock.NewMockKarl(gomock.NewController(t))
	any := gomock.Any()
	karl.EXPECT().Find(any, any, any, any).
		Return(recall.Answer{}, context.DeadlineExceeded)
	got := ask(t, karl, `{"find":"quokka"}`, serve.Currency{})
	if !strings.HasPrefix(got, "karl failed: ") {
		t.Errorf("got %q", got)
	}
}
