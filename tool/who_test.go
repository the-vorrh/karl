// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"go.uber.org/mock/gomock"
)

// madeID is a made up session id, and the forms it is asked for in.
const madeID = "01234567-made-up-session"

// TestWhoTakesASessionsID asks for a session by each form of its id, in a
// search and for a file, and by a name that is also an id.
//
//	tests: question.party, question.identified, calls
//	behaviour: who takes a session's id, and a name wins over an id
//	ft:id=karl.tool.who.a_sessions_id
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestWhoTakesASessionsID(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	forms := []string{madeID, "claude:" + madeID, "01234567"}
	for _, form := range append(forms, "ada") {
		m.knows(form, "claude:key")
	}
	var asked []stream.Who
	m.recall.EXPECT().Find(gomock.Any(), gomock.Any(), gomock.Any(),
		gomock.Any()).AnyTimes().DoAndReturn(func(_ context.Context,
		_ string, span stream.Span, _ int) (recall.Answer, error) {
		asked = span.Who
		return recall.Answer{}, nil
	})
	m.recall.EXPECT().Naming(gomock.Any(), gomock.Any(), gomock.Any(),
		gomock.Any()).AnyTimes().DoAndReturn(func(_ context.Context,
		_ recall.Asked, span stream.Span, _ int) (recall.Naming, error) {
		asked = span.Who
		return recall.Naming{}, nil
	})
	m.store.EXPECT().Nearest(gomock.Any(), gomock.Any(), gomock.Any()).
		AnyTimes()
	for _, field := range []string{`"find":"x"`, `"file":"a.go"`} {
		for _, form := range forms {
			asked = nil
			ask(t, k, `{`+field+`,"who":["`+form+`"]}`)
			if !slices.Equal(asked,
				[]stream.Who{{Session: "claude:key"}}) {
				t.Errorf("%s by %q asked for %v", field, form, asked)
			}
		}
	}
	ask(t, k, `{"find":"x","who":["ada"]}`)
	if !slices.Equal(asked, []stream.Who{{Name: "ada"}}) {
		t.Errorf("a name that is also an id asked for %v", asked)
	}
}

// TestAnIDThatFitsNoneOrSeveralIsRefused asks by an id no session has and
// by one that two have. Nothing is searched, and neither is "none".
//
//	tests: question.party, question.identified, unknown
//	behaviour: refuses an id that fits no session or several, naming them
//	anti-test of: TestWhoTakesASessionsID
//	ft:id=karl.tool.who.an_id_that_fits_none_or_several
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAnIDThatFitsNoneOrSeveralIsRefused(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	m.ids["01234567"] = []store.Identity{
		{Key: "claude:1", Platform: "claude", Native: "01234567-a"},
		{Key: "claude:2", Platform: "claude", Native: "01234567-b"}}
	for asked, says := range map[string]string{
		"01234567": `more than one session is "01234567", so ask for ` +
			`one: claude:01234567-a, claude:01234567-b`,
		madeID:             "no name or session",
		"claude:" + madeID: "no name or session",
		"claude:made":      "no name or session",
	} {
		got := ask(t, k, `{"find":"x","who":["`+asked+`"]}`)
		want(t, got, helpMost, says)
		if strings.HasPrefix(got, "none") {
			t.Errorf("%s: answered %q", asked, got)
		}
	}
}
