package recall

import (
	"context"
	"fmt"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
)

// noteSpan tells a slow story which span was asked for.
func noteSpan(ctx context.Context, span stream.Span) {
	if measure.On(ctx) {
		measure.Note(ctx, "span", fmt.Sprintf("%+v", span))
	}
}
