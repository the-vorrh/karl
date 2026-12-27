// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package lines_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/lines"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// branched is a conversation with an untimed message, one hidden, one put
// in, one with a finding, and a second branch, and a very long message.
func branched() []*vulturev1.Event {
	long := strings.Repeat("made up words ", 400_000)
	unread := &vulturev1.Finding{}
	unread.SetCite(cite("m3", 5))
	unread.SetKind(vulturev1.FindingKind_FINDING_KIND_UNKNOWN_TYPE)
	return []*vulturev1.Event{
		noted("m1", 1, 1), said("m1", 1, long),
		noted("m2", 2, 0), turn("m2", 2,
			vulturev1.TurnKind_TURN_KIND_HARNESS, "put in"),
		noted("m3", 3, 3), turn("m3", 3,
			vulturev1.TurnKind_TURN_KIND_META, "hidden"),
		vulturev1.Event_builder{Finding: unread}.Build(),
		noted("m4", 4, 4), said("m4", 4, "the other way"),
	}
}

// TestAConversationComesBack reads every event of a made conversation.
//
//	tests: ReadAll, Source.Items
//	behaviour: gives every event in order, keyed, placed and timed
//	ft:id=karl.lines.read.comes_back
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestAConversationComesBack(t *testing.T) {
	t.Parallel()
	made := branched()
	source, got := only(t, made...)
	if source.Session.Key != "chatgpt:c" || !source.Whole ||
		source.Session.About.GetTitle() != "made c" || len(got) != len(made) {
		t.Fatal(source.Session, source.Whole, len(got))
	}
	// Minutes after base: its own, its record's, or the last before.
	minutes := []int{1, 1, 1, 1, 3, 3, 3, 4, 4}
	keys := map[string]bool{}
	for i, item := range got {
		keys[item.Key] = true
		want := base.Add(time.Duration(minutes[i]) * time.Minute)
		if !proto.Equal(item.Event, made[i]) || !item.Time.Equal(want) ||
			item.Position != int64(i+1) ||
			!strings.HasPrefix(item.Key, "chatgpt:") {
			t.Errorf("item %d: %s at %v", i, item.Key, item.Time)
		}
	}
	if len(keys) != len(made) {
		t.Errorf("%d keys for %d events", len(keys), len(made))
	}
}

// TestKeysOutlastANewerExport reads a conversation again after a branch has
// been put before the others and a message said otherwise.
//
//	tests: Source.Items
//	behaviour: keys an event the same wherever it lies and whatever it says
//	ft:id=karl.lines.key.newer_export
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=both-cases-here
//	added: 2026-12-23
func TestKeysOutlastANewerExport(t *testing.T) {
	t.Parallel()
	nameless := func(line int) *vulturev1.Event {
		return said("", line, "cites no message")
	}
	_, old := only(t, noted("m1", 1, 1), said("m1", 1, "was"), nameless(2))
	_, now := only(t, noted("m0", 1, 1), said("m0", 1, "a new branch"),
		noted("m1", 2, 1), said("m1", 2, "is now"), nameless(3))
	for i, at := range []int{2, 3, 4} {
		if old[i].Key != now[at].Key {
			t.Errorf("event %d has a new key", i)
		}
	}
	for _, added := range now[:2] {
		if slices.ContainsFunc(old, same(added.Key)) {
			t.Errorf("a new event took the key of an old one")
		}
	}
}

// TestAGeneratedHistoryComesBack writes a made history's sessions as files
// and reads them.
//
//	tests: ReadAll
//	behaviour: gives back every event of every kind that was written
//	ft:id=karl.lines.read.generated
//	ft:role=correctness
//	ft:inputs=seeded-rng:5
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-by=TestABadLineFailsItsSource
//	added: 2026-12-23
func TestAGeneratedHistoryComesBack(t *testing.T) {
	t.Parallel()
	var files []string
	written := map[string][]*vulturev1.Event{}
	made := generate.New(generate.Plan{Seed: 5, Events: 600})
	for source, err := range made.Sources() {
		if err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("g%d", len(written))
		for item, err := range source.Items {
			if err != nil {
				t.Fatal(err)
			}
			written[id] = append(written[id], item.Event)
		}
		files = append(files, id+".jsonl",
			conversation(t, id, written[id]...))
	}
	sources, errs := all(put(t, files...))
	if len(errs) != 0 || len(sources) != len(written) {
		t.Fatal(len(sources), len(written), errs)
	}
	for _, source := range sources {
		got, err := drain(source)
		want := written[source.Session.About.GetId()]
		if err != nil || !slices.EqualFunc(got, want, holds) {
			t.Errorf("%s: %d of %d, %v", source.Session.Key, len(got),
				len(want), err)
		}
	}
}

// TestTwoFoldersOfOneConversation gives one conversation in two folders.
//
//	tests: ReadAll
//	behaviour: reads the later folder's copy and says which it passed over
//	ft:id=karl.lines.list.twice
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-by=TestAConversationComesBack
//	added: 2026-12-23
func TestTwoFoldersOfOneConversation(t *testing.T) {
	t.Parallel()
	old := put(t, "a.jsonl", conversation(t, "c", said("m", 1, "was")))
	now := put(t, "a.jsonl", conversation(t, "c", said("m", 1, "is")),
		"counts.txt", "not a conversation")
	if err := os.Mkdir(filepath.Join(now.Path, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	sources, errs := all(old, now)
	if len(sources) != 1 || len(errs) != 1 ||
		!strings.Contains(errs[0].Error(), old.Path) {
		t.Fatal(len(sources), errs)
	}
	got, err := drain(sources[0])
	if err != nil || got[0].Event.GetTurn().GetTexts()[0] != "is" {
		t.Error(got, err)
	}
}

// TestStoppingEarly stops after the first source, and after its first item.
//
//	tests: ReadAll, Source.Items
//	behaviour: gives nothing more once the caller stops
//	ft:id=karl.lines.read.stops
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestStoppingEarly(t *testing.T) {
	t.Parallel()
	dir := put(t, "a.jsonl", conversation(t, "c", branched()...),
		"b.jsonl", conversation(t, "d", said("m", 1, "also")))
	sources, items := 0, 0
	for source, err := range lines.ReadAll(dir) {
		sources++
		for range source.Items {
			items++
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		break
	}
	if sources != 1 || items != 1 {
		t.Errorf("%d sources, %d items", sources, items)
	}
}

// TestKeysAndTimesAreKept pins the keys of a record, of a turn that cites it
// and of one that cites nothing, and the time of a turn with none.
//
//	tests: keyer.item, keyer.when
//	behaviour: keeps every key from one build to the next, and gives a turn
//	its own message's time
//	ft:id=karl.lines.key.kept
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	anti-test of: TestKeysOutlastANewerExport
//	added: 2026-12-23
func TestKeysAndTimesAreKept(t *testing.T) {
	t.Parallel()
	_, got := only(t, noted("m1", 1, 1), noted("m2", 2, 5),
		said("m1", 3, "cites one"), said("", 4, "cites none"))
	// A key that changes stores every event a second time.
	keys := []string{got[0].Key, got[1].Key, got[2].Key, got[3].Key}
	if !slices.Equal(keys, []string{
		"chatgpt:df339f09792b7997504523e67ffbca2cb77a2109ebea234b4840d7b124cb4c3e",
		"chatgpt:9f478022230048d752c0d9601546d1251be1c2757d424e8fb5b937729f4e0264",
		"chatgpt:aae9d0b6394bd74380d06c4792f166bc4109f4857d39b002d38e7e6f8298522f",
		"chatgpt:7ce7c56c2987b32a08a82ca553afecb38ef242f1ecde0df099b154e68366d921",
	}) {
		t.Error("keys of old have changed:", keys)
	}
	if want := stamped(1).AsTime(); !got[2].Time.Equal(want) {
		t.Error("its message was said at", want, "not", got[2].Time)
	}
}
