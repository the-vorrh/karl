// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package shim

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/the-vorrh/karl/internal/shim/shimmock"
	"github.com/the-vorrh/karl/serve"
	"go.uber.org/mock/gomock"
)

// TestAHarnessNeedSayNothing calls with no arguments at all, from a harness
// that said nothing of itself.
//
//	tests: Dial.call, client
//	behaviour: a call with no arguments, unnamed, asks the empty object
//	anti-test of: TestOneTool
//	ft:id=karl.internal.shim.unnamed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAHarnessNeedSayNothing(t *testing.T) {
	t.Parallel()
	karl := shimmock.NewMockAsker(gomock.NewController(t))
	karl.EXPECT().Ask(gomock.Any(), []byte("{}")).Return(serve.Reply{}, nil)
	named := "unasked"
	d := Dial(func(harness string) Asker {
		named = harness
		return karl
	})
	_, err := d.call(t.Context(), &mcp.CallToolRequest{
		Session: &mcp.ServerSession{}, Params: &mcp.CallToolParamsRaw{}},
		&handing{})
	if err != nil || named != "" {
		t.Errorf("asked as %q, %v", named, err)
	}
}
