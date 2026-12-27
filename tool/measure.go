package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/the-vorrh/karl/measure"
)

// move names what a request asks for, as it is timed.
func move(req Request) string {
	switch {
	case req.Pull != "":
		return "pull"
	case req.File != "":
		return "file"
	case strings.TrimSpace(req.Find) != "":
		return "find"
	case req.told():
		return "over"
	}
	return "latest"
}

// timed starts timing a request, and returns what to end it with: the
// answer's size is counted, and a slow one keeps the whole request.
func timed(
	ctx context.Context, req Request,
) (context.Context, func(answer string, err error)) {
	ctx, m := measure.Begin(ctx, "tool."+move(req))
	if measure.On(ctx) {
		// A request is words and names, which encode without fail.
		asked, _ := json.Marshal(req)
		measure.Note(ctx, "asked", string(asked))
	}
	return ctx, func(answer string, err error) {
		measure.Add(ctx, "answered", int64(len(answer)))
		var no refusal
		if errors.As(err, &no) {
			err = nil
		}
		m.End(&err)
	}
}
