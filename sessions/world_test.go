// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"slices"
	"sync"
	"testing"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// heard is one generated session, read to its end once for the tests that
// only look at it.
type heard struct {
	id     string
	source stream.Source
	// read and again are two readings of the source's items.
	read, again []stream.Item
	events      []*vulturev1.Event
}

// items are the first reading, in a slice of the caller's own.
func (of heard) items() []stream.Item { return slices.Clone(of.read) }

// replayed is the source with its items given from what was read, which
// needs no file.
func (of heard) replayed() stream.Source {
	source := of.source
	source.Items = func(yield func(stream.Item, error) bool) {
		for _, item := range of.read {
			if !yield(item, nil) {
				return
			}
		}
	}
	return source
}

// world is every generated session, by name. It is made by whichever test
// asks first, and nothing in it is written to afterwards.
var world struct {
	sync.Once
	all map[string]heard
}

// everyRead is the world. The files are the first test's, and are gone with
// it, so all that is wanted of them is read here.
func everyRead(t *testing.T) map[string]heard {
	t.Helper()
	world.Do(func() {
		all := map[string]heard{}
		for name, from := range everySession(t) {
			all[name] = heard{id: from.session.GetId(),
				source: from.source(), read: from.items(t),
				again: from.items(t), events: from.events(t)}
		}
		world.all = all
	})
	if world.all == nil {
		t.Fatal("the generated sessions could not be read")
	}
	return world.all
}
