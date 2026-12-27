// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"context"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
)

// TestLookupsLeftOutAreTold asks each way where four lookups were left out,
// with a line to give and with none.
//
//	tests: leftOut, question.listing, question.nothing, question.file
//	behaviour: every answer says how many lookups it left out, and a
//	request for them takes them
//	ft:id=karl.tool.lookups.told
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestNothing
//	added: 2026-12-23
func TestLookupsLeftOutAreTold(t *testing.T) {
	t.Parallel()
	line := store.Stored{ID: 1, Ref: strings.Repeat("a", 32), Time: day(0),
		Event: turn(vulturev1.Role_ROLE_USER, "otter")}
	found := recall.Found{Stored: line, Snippet: "otter", Matches: 1}
	for name, c := range map[string]struct {
		request string
		find    recall.Answer
		named   recall.Naming
		asked   bool
	}{
		"lines": {request: `{"find":"otter"}`, find: recall.Answer{
			Found: []recall.Found{found}, Total: 1, Lookups: 4}},
		"none": {request: `{"find":"otter"}`,
			find: recall.Answer{Lookups: 4}},
		"calls": {request: `{"file":"a.go"}`, named: recall.Naming{
			Calls: []recall.Call{{Stored: line}}, Total: 1, Lookups: 4}},
		"no calls": {request: `{"file":"a.go"}`,
			named: recall.Naming{Lookups: 4}},
		"wanted": {request: `{"find":"otter","lookups":true}`, asked: true,
			find: recall.Answer{Found: []recall.Found{found}, Total: 1}},
	} {
		m, k := mocked(t)
		m.recall.EXPECT().Find(gomock.Any(), gomock.Any(), gomock.Any(),
			gomock.Any()).AnyTimes().DoAndReturn(
			func(_ context.Context, _ string, span stream.Span,
				_ int) (recall.Answer, error) {
				if span.Lookups != c.asked {
					t.Error(name, "asked for lookups:", span.Lookups)
				}
				return c.find, nil
			})
		m.recall.EXPECT().Naming(gomock.Any(), gomock.Any(),
			gomock.Any(), gomock.Any()).AnyTimes().Return(c.named, nil)
		m.finds(c.find)
		got := ask(t, k, c.request)
		if strings.Contains(got, "4 lookups left out") == c.asked {
			t.Errorf("%s: %q", name, got)
		}
	}
}
