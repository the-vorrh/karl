// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/the-vorrh/karl/internal/client"
	"github.com/the-vorrh/karl/internal/client/clientmock"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/tool"
	"github.com/the-vorrh/puzzlemouth/pzm"
	"github.com/the-vorrh/puzzlemouth/pzmtest"
	"go.uber.org/mock/gomock"
)

// posted runs karl mail against a karl that answers so, and gives what it
// was asked. Mail is to be said to have come so many times.
func posted(
	t *testing.T, session, input string, reply serve.Reply, fail error,
	comes int,
	args ...string,
) (pzmtest.Result, []tool.Request) {
	t.Helper()
	var asked []tool.Request
	build := func(ctl *gomock.Controller) *pzm.Tool {
		karl := clientmock.NewMockKarl(ctl)
		if reply.Receipt != "" && fail == nil {
			karl.EXPECT().Received(gomock.Any(), reply.Receipt).Times(
				comes)
		}
		karl.EXPECT().Ask(gomock.Any(), gomock.Any()).AnyTimes().
			DoAndReturn(func(_ context.Context, request []byte) (
				serve.Reply, error) {
				var one tool.Request
				if err := json.Unmarshal(request, &one); err != nil {
					t.Error(err)
				}
				asked = append(asked, one)
				return reply, fail
			})
		w := newWorld(defaults(), func(string, string) client.Karl {
			return karl
		})
		w.session = session
		return w.tool()
	}
	return pzmtest.Run(t, build, pzmtest.NewFixture(
		append([]string{"mail"}, args...)...).WithInput(input).
		WithConfig(fstest.MapFS{"karl/config": {
			Data: []byte("dir /k\n")}})), asked
}

// some is an answer with mail in it.
var some = serve.Reply{Answer: "1 message for ada\n#1 bo «moved»",
	Receipt: "slip"}

// TestMailVerb looks at mail, and takes it only when told to.
//
//	tests: verbs.mail
//	behaviour: a look gives a time, so that nothing is counted as read
//	ft:id=karl.cmd.mail
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-26
func TestMailVerb(t *testing.T) {
	t.Parallel()
	got, asked := posted(t, "", "", some, nil, 1, "ada")
	if got.Code() != 0 || !strings.Contains(got.Output(), "«moved»") ||
		len(asked) != 1 || asked[0].Mail != "ada" || asked[0].From == "" {
		t.Errorf("a look: %+v asked %+v", got, asked)
	}
	_, asked = posted(t, "", "", some, nil, 1, "ada", "--take")
	if len(asked) != 1 || asked[0].From != "" {
		t.Errorf("taken: asked %+v", asked)
	}
	for _, args := range [][]string{{}, {"ada", "--take", "--from",
		"2031"}} {
		got, asked = posted(t, "", "", some, nil, 0, args...)
		if got.Code() != 1 || len(asked) != 0 {
			t.Errorf("%q: %+v asked %+v", args, got, asked)
		}
	}
	if _, asked = posted(t, "made", "", some, nil, 1, "--take"); len(asked) != 1 ||
		asked[0].Mail != "made" {
		t.Errorf("in a session: asked %+v", asked)
	}
}

// TestMailHook holds an agent back only for mail, and once a turn.
//
//	tests: verbs.mailHook, stopping, tool.HasMail
//	behaviour: blocks for new mail, and else says nothing and ends well
//	ft:id=karl.cmd.mail.hook
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-26
func TestMailHook(t *testing.T) {
	t.Parallel()
	const stop = `{"session_id":"made","stop_hook_active":false}`
	for name, c := range map[string]struct {
		input  string
		reply  serve.Reply
		fail   error
		blocks bool
		asks   int
		comes  int
	}{
		"mail": {stop, some, nil, true, 1, 1},
		"none": {stop, serve.Reply{Answer: "no new mail for ada"},
			nil, false, 1, 0},
		"refused":    {stop, serve.Reply{Reason: "no name"}, nil, false, 1, 0},
		"no karl":    {stop, serve.Reply{}, serve.ErrNotRunning, false, 1, 0},
		"failed":     {stop, serve.Reply{}, errors.New("made"), false, 1, 0},
		"again":      {`{"session_id":"made","stop_hook_active":true}`, some, nil, false, 0, 0},
		"not JSON":   {"made up", some, nil, false, 0, 0},
		"no session": {`{}`, some, nil, false, 0, 0},
	} {
		got, asked := posted(t, "", c.input, c.reply, c.fail,
			c.comes, "--hook")
		if got.Code() != 0 || len(asked) != c.asks ||
			strings.Contains(got.Output(), `"decision":"block"`) != c.blocks ||
			!c.blocks && got.Output() != "" {
			t.Errorf("%s: %+v asked %+v", name, got, asked)
		}
	}
	_, asked := posted(t, "", stop, some, nil, 1, "ada", "--hook")
	if len(asked) != 1 || asked[0].Mail != "ada" || asked[0].From != "" {
		t.Errorf("by name: asked %+v", asked)
	}
}
