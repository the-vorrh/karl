// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

// The keys of a few events built by hand. A key that changes here changes
// for everything already stored: all history is then stored a second time,
// under new keys. Do not mend this test by copying in the new values unless
// that is what is meant.

import (
	"testing"
	"time"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// pinned are events, the platform each is keyed for, and the digest its key
// ends in.
var pinned = []struct {
	event, platform, key string
}{
	{"turn", claude, "e342707b3286a69bb95ab83b517949bf" +
		"7cd8b50a596497cab5eee019c01aa823"},
	{"call", claude, "8a411648f375f93582af1ea7e9fda912" +
		"133aac604676da0863ab2336750046a1"},
	{"result", claude, "091348100eb467a694235b1bce594fac" +
		"2c49f57a3026a8779ff925cdc0a9a29f"},
	{"name", claude, "d89b5bfe57f4f026dcc586c2c6b6616f" +
		"81b6d35ffad97021aeb4079c5f789047"},
	{"refusal", claude, "f3d9efea78f399240eb65c0a3e2ed5b3" +
		"518e337234a8b0d878fd196aeea1c018"},
	{"finding", claude, "ccb1f1971381491a6a070bfcb6f18a8a" +
		"0beee65934a0ae48fd5479a9840d36d6"},
	{"record", claude, "216d56bed288cfe1538bdc75bf740971" +
		"bf81abd66743798ed1fd0913d5f9d7d1"},
	{"boundary", claude, "f3b1116452d396fc52f5d2a1212e0b14" +
		"e2bfa3290a799d3f50ee3580ab21b1da"},
	{"turn", codex, "c436aff33c8b659662ca5a0c643c91a9" +
		"e26e8ea6e10ee8459f933d13d78918fa"},
	{"turn", "crush", "3c1c900ad01566ac6d72c37d5571a5b7" +
		"254f48785dc0036fa2e46830a9eacaf8"},
	{"result", gemini, "cdafa9134351e88cd63ee1db9a019003" +
		"0fb87eb99c0a335ec3d4f85d13e3753e"},
}

// The keys of a Claude Code line with no id and of a queued message.
const (
	lineKey = "claude:0cd8dbd4a8559f7767cf8a6486a0d99b" +
		"4c42c5146e9fe00c64fe4c038264949c"
	queuedKeyNow = "claude:8be38036e05b1a73bf6e129922e99028" +
		"f195564b8a1592a551897c77a69d1af6"
)

// TestKeysArePinned checks them, with a Claude Code line that has no id, a
// message delivered mid-turn and a result Gemini can move.
//
//	tests: chooser.key, chooser.queuedKey
//	behaviour: holds the keys of hand built events to their values
//	ft:id=karl.sessions.pinned.keys_are_pinned
//	ft:role=regression
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAKeyChangesOnlyWithWhatWasSaid
//	added: 2026-12-22
func TestKeysArePinned(t *testing.T) {
	t.Parallel()
	events := byHand()
	call := new(vulturev1.Cite)
	call.SetRecord("made-up-asked")
	events["result"].GetResult().SetCall(call)
	for _, each := range pinned {
		got := keyOf(each.platform, events[each.event])
		if got != each.platform+":"+each.key {
			t.Errorf("%s %s is now %q", each.platform, each.event, got)
		}
	}
	others(t, events["turn"])
}

// others are the keys made without a record's id.
func others(t *testing.T, turn *vulturev1.Event) {
	t.Helper()
	unnamed := built1(vulturev1.Event_builder{Turn: turn.GetTurn()})
	citeOf(unnamed).ClearRecord()
	if got := keyOf(claude, unnamed); got != lineKey {
		t.Errorf("a line with no id is now %q", got)
	}
	written := typedAt.Format(time.RFC3339Nano)
	got := newChooser(claude, "made-up").queuedKey(written, turn)
	if got != queuedKeyNow {
		t.Errorf("a queued message is now %q", got)
	}
}
