// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package shim_test

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/janearc/karl/internal/shim"
	"github.com/janearc/karl/internal/shim/shimmock"
	"github.com/janearc/karl/serve"
	"github.com/janearc/karl/tool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/mock/gomock"
)

// joined runs the shim with an SDK client on its two pipes, and gives the
// client's session. The harness must be passed on by name.
func joined(t *testing.T, asker shim.Asker) *mcp.ClientSession {
	t.Helper()
	fromClient, toShim := io.Pipe()
	fromShim, toClient := io.Pipe()
	ran := make(chan error, 1)
	go func() {
		ran <- shim.Run(context.Background(), fromClient, toClient, "v0",
			func(harness string) shim.Asker {
				if harness != "made-up-harness" {
					t.Errorf("asked as %q", harness)
				}
				return asker
			})
	}()
	client := mcp.NewClient(
		&mcp.Implementation{Name: "made-up-harness", Version: "1"}, nil)
	session, err := client.Connect(t.Context(),
		&mcp.IOTransport{Reader: fromShim, Writer: toShim}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = session.Close()
		if err := <-ran; err != nil {
			t.Error(err)
		}
	})
	return session
}

// call calls the tool and says what came back.
func call(
	t *testing.T, s *mcp.ClientSession, arguments any,
) (string, bool) {
	t.Helper()
	got, err := s.CallTool(t.Context(),
		&mcp.CallToolParams{Name: "karl", Arguments: arguments})
	if err != nil {
		t.Fatal(err)
	}
	return got.Content[0].(*mcp.TextContent).Text, got.IsError
}

// TestOneTool lists what the shim offers and calls it.
//
//	tests: Run
//	behaviour: offers one tool, declared as one that reads, and passes a call on
//	ft:id=karl.internal.shim.one_tool
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestOneTool(t *testing.T) {
	t.Parallel()
	asker := shimmock.NewMockAsker(gomock.NewController(t))
	asker.EXPECT().Ask(gomock.Any(), []byte(`{"find":"a"}`)).
		Return(serve.Reply{Answer: "found it"}, nil)
	asker.EXPECT().Ask(gomock.Any(), []byte(`{}`)).
		Return(serve.Reply{Answer: "latest"}, nil)
	s := joined(t, asker)
	listed, err := s.ListTools(t.Context(), nil)
	if err != nil || len(listed.Tools) != 1 || listed.Tools[0].Name != "karl" ||
		listed.Tools[0].Description != tool.Description {
		t.Fatalf("listed %+v, %v", listed, err)
	}
	if is := listed.Tools[0].Annotations; is == nil || !is.ReadOnlyHint ||
		is.OpenWorldHint == nil || *is.OpenWorldHint {
		t.Errorf("declared as %+v, not as one that only reads", is)
	}
	got, failed := call(t, s, map[string]any{"find": "a"})
	bare, also := call(t, s, nil)
	if got != "found it" || bare != "latest" || failed || also {
		t.Errorf("got %q %v and %q %v", got, failed, bare, also)
	}
}

// TestWhatIsNotAnswerIsAnError has karl refuse, be absent and break.
//
//	tests: Run
//	behaviour: gives a refusal or an absent karl as a tool error in a line
//	anti-test of: TestOneTool
//	ft:id=karl.internal.shim.errors
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestWhatIsNotAnswerIsAnError(t *testing.T) {
	t.Parallel()
	asker := shimmock.NewMockAsker(gomock.NewController(t))
	some := gomock.Any()
	gomock.InOrder(
		asker.EXPECT().Ask(some, some).
			Return(serve.Reply{Reason: `unknown field "x"`}, nil),
		asker.EXPECT().Ask(some, some).
			Return(serve.Reply{}, serve.ErrNotRunning),
		asker.EXPECT().Ask(some, some).
			Return(serve.Reply{}, errors.New("made up")),
	)
	s := joined(t, asker)
	for _, want := range []string{`unknown field "x"`, shim.Absent,
		"karl could not be asked: made up"} {
		got, failed := call(t, s, map[string]any{})
		if got != want || !failed {
			t.Errorf("got %q, %v; want %q", got, failed, want)
		}
	}
}
