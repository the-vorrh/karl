package recall

import (
	"context"
	"fmt"

	"github.com/janearc/karl/measure"
	"github.com/janearc/karl/stream"
)

// noteSpan tells a slow story which span was asked for.
func noteSpan(ctx context.Context, span stream.Span) {
	if measure.On(ctx) {
		measure.Note(ctx, "span", fmt.Sprintf("%+v", span))
	}
}
