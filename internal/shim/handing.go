package shim

import (
	"context"
	"encoding/json"
	"io"
	"slices"
	"sync"
	"time"
)

const (
	// tell bounds telling karl that an answer was handed on.
	tell = 2 * time.Second
	// dueMost is how many answers may be on their way out. A call given up
	// leaves one that is never written.
	dueMost = 16
)

// handing is the way out to a harness. It tells karl of each answer that has
// a receipt once it has been written, and not when it is made, since a call
// may be given up in between.
type handing struct {
	out io.Writer
	mu  sync.Mutex
	due []due
}

// due is an answer on its way out, and what to do when it is.
type due struct {
	text string
	told func(context.Context)
}

// expect notes an answer that is about to be written.
func (h *handing) expect(text string, told func(context.Context)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.due = append(h.due, due{text, told})
	h.due = h.due[max(len(h.due)-dueMost, 0):]
}

// Write writes a message, and tells karl of the answer in it.
func (h *handing) Write(message []byte) (int, error) {
	n, err := h.out.Write(message)
	if err != nil {
		return n, err
	}
	if told := h.went(message); told != nil {
		ctx, cancel := context.WithTimeout(context.Background(), tell)
		defer cancel()
		told(ctx)
	}
	return n, nil
}

// went takes the answer that a message is off those due, and gives what is
// to be done about it, or nil when it is none of them.
func (h *handing) went(message []byte) func(context.Context) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.due) == 0 {
		return nil
	}
	var wrote struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if json.Unmarshal(message, &wrote) != nil ||
		len(wrote.Result.Content) != 1 {
		return nil
	}
	i := slices.IndexFunc(h.due, func(one due) bool {
		return one.text == wrote.Result.Content[0].Text
	})
	if i < 0 {
		return nil
	}
	told := h.due[i].told
	h.due = slices.Delete(h.due, i, i+1)
	return told
}

// Close leaves the harness's stream open, since it is not the shim's.
func (*handing) Close() error { return nil }
