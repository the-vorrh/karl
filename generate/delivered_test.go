// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package generate_test

import (
	"strings"
	"testing"

	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/stream"
)

// TestSentByWhom reads who sent each made delivery with karl's rule, and
// compares. The forms are those the rule was written from, so this holds
// the two together and does not say how often a real message is read right.
//
//	tests: Made.Delivered, stream.Said, stream.Sent
//	behaviour: every made delivery is read as from who sent it
//	ft:id=karl.generate.delivered.sent_by
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-by=TestNothingDelivered
//	added: 2026-12-23
func TestSentByWhom(t *testing.T) {
	t.Parallel()
	made := generate.New(generate.Plan{Seed: 1, Sessions: 48,
		Events: 4800, Delivered: 5})
	truth := made.Delivered()
	read := map[stream.Speaker]int{}
	for source, err := range made.Sources() {
		if err != nil {
			t.Fatal(err)
		}
		sub := source.Session.About.GetParentSession() != ""
		for item, err := range source.Items {
			want, delivered := truth[item.Key]
			if err != nil || !delivered {
				continue
			}
			got := stream.Sent(stream.Said(item.Event), sub)
			if got != want {
				t.Errorf("%s: %d, want %d", item.Key, got, want)
			}
			read[got]++
		}
	}
	t.Logf("%d deliveries, by who they are read as from: %v",
		len(truth), read)
	if len(truth) != 48*5 || read[stream.Harness] < read[stream.Agent] {
		t.Errorf("%d deliveries, %v", len(truth), read)
	}
}

// TestNothingDelivered checks a plan that asks for none has none, and is
// the stream it was.
//
//	tests: Made.Delivered, writer.deliver
//	behaviour: no delivery unless asked
//	anti-test of: TestSentByWhom
//	ft:id=karl.generate.delivered.none
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestNothingDelivered(t *testing.T) {
	t.Parallel()
	made := generate.New(generate.Plan{Seed: 1})
	for source, err := range made.Sources() {
		for item := range source.Items {
			if err != nil || strings.Contains(item.Key, "/mid/") {
				t.Fatal(item.Key, err)
			}
		}
	}
	if n := len(made.Delivered()); n != 0 {
		t.Errorf("%d delivered", n)
	}
}
