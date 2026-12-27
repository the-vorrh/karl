// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package shim

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

// broken is a harness that has gone.
type broken struct{}

// Write fails.
func (broken) Write([]byte) (int, error) { return 0, errors.New("made up") }

// message is an answer as MCP writes it.
func message(t *testing.T, text string) []byte {
	t.Helper()
	line, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1,
		"result": said(text, false)})
	if err != nil {
		t.Fatal(err)
	}
	return append(line, '\n')
}

// TestHanding says that an answer came once it has been written.
//
//	tests: handing.Write, handing.expect, handing.went
//	behaviour: tells of each answer once, after its own message is written
//	ft:id=karl.internal.shim.handing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-26
func TestHanding(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	var told []string
	h := &handing{out: &out}
	expect := func(text string) {
		h.expect(text, func(context.Context) {
			told = append(told, text)
		})
	}
	const one, two = "1 message for ada\n#1 bo «a <b> & c»", "another"
	expect(one)
	expect(two)
	for _, step := range []struct {
		wrote []byte
		told  []string
	}{
		{message(t, "something else"), nil},
		{[]byte("not JSON\n"), nil},
		{message(t, two), []string{two}},
		{message(t, one), []string{two, one}},
		{message(t, one), []string{two, one}},
	} {
		if _, err := h.Write(step.wrote); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(told, step.told) {
			t.Errorf("after %.40q told %q", step.wrote, told)
		}
	}
}

// TestAntiHanding says nothing of an answer that could not be written, and
// forgets those that never are.
//
//	tests: handing.Write, handing.expect
//	behaviour: an answer that did not go out is not said to have come
//	anti-test of: TestHanding
//	ft:id=karl.internal.shim.handing.lost
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-26
func TestAntiHanding(t *testing.T) {
	t.Parallel()
	h := &handing{out: broken{}}
	for range 3 * dueMost {
		h.expect("mail", func(context.Context) { t.Error("told") })
	}
	if _, err := h.Write(message(t, "mail")); err == nil {
		t.Error("a write that failed was taken for one that did not")
	}
	if len(h.due) != dueMost {
		t.Errorf("%d are kept", len(h.due))
	}
}
