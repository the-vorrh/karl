// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package lines_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/lines"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// secret is a word no error may repeat.
const secret = "hushword"

// TestABadLineFailsItsSource spoils the third line of a file in each way.
//
//	tests: Source.Items
//	behaviour: fails the source by file and line, quoting nothing
//	anti-test of: TestAConversationComesBack
//	ft:id=karl.lines.read.bad_line
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestABadLineFailsItsSource(t *testing.T) {
	t.Parallel()
	good := conversation(t, "c", said("m1", 1, "fine"))
	for what, bad := range map[string]string{
		"not JSON":    secret + "\n",
		"torn":        `{"event":{"turn":{"texts":["` + secret,
		"not ours":    `{"event":{"turn":{"` + secret + `":1}}}` + "\n",
		"a wrong one": `{"event":{"turn":{"time":"` + secret + `"}}}` + "\n",
		"no kind":     `{"event":{},"note":"` + secret + `"}` + "\n",
		"no event":    `{"note":"` + secret + `"}` + "\n",
		"partly ours": `{"event":{"turn":{"texts":["` + secret +
			`"]},"x":1}}` + "\n",
		"more after": `{"event":{"turn":{}}}` + secret + "\n",
		"a session":  text(t, "session", session(secret)),
		"not text": `{"event":{"turn":{"texts":["` + secret +
			"\xff" + `"]}}}` + "\n",
	} {
		dir := put(t, "a.jsonl", good+"\n"+bad,
			"b.jsonl", conversation(t, "d", said("m", 1, "also")))
		sources, errs := all(dir)
		if len(sources) != 2 || len(errs) != 0 {
			t.Fatal(what, len(sources), errs)
		}
		got, err := drain(sources[0])
		where := filepath.Join(dir.Path, "a.jsonl") + ":4: "
		if err == nil || !strings.Contains(err.Error(), where) ||
			strings.Contains(err.Error(), secret) || len(got) != 1 {
			t.Errorf("%s: %d events, %v", what, len(got), err)
		}
		if _, err := drain(sources[1]); err != nil {
			t.Errorf("%s: the other failed: %v", what, err)
		}
	}
}

// TestFilesWithNoSession lists files that do not begin with one, and a
// folder that is not there.
//
//	tests: ReadAll
//	behaviour: names a file it cannot list and lists the rest
//	anti-test of: TestAGeneratedHistoryComesBack
//	ft:id=karl.lines.list.no_session
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestFilesWithNoSession(t *testing.T) {
	t.Parallel()
	dir := put(t, "a.jsonl", "", "b.jsonl", secret+"\n",
		"c.jsonl", text(t, "event", said("m", 1, secret)),
		"d.jsonl", `{"session":{"title":"`+secret+`"}}`+"\n",
		"g.jsonl", `{"session":{"id":"s","x":"`+secret+`"}}`+"\n",
		"z.jsonl", conversation(t, "c", said("m", 1, "fine")))
	err := errors.Join(
		os.Mkdir(filepath.Join(dir.Path, "e.jsonl"), 0o700),
		os.Symlink("nowhere", filepath.Join(dir.Path, "f.jsonl")))
	if err != nil {
		t.Fatal(err)
	}
	gone := lines.Dir{Platform: "chatgpt", Path: dir.Path + "-gone"}
	sources, errs := all(dir, gone)
	said := errors.Join(errs...).Error()
	if len(sources) != 1 || len(errs) != 8 ||
		strings.Contains(said, secret) {
		t.Fatal(len(sources), said)
	}
	for _, name := range []string{"a.jsonl", "b.jsonl:1", "c.jsonl:1",
		"d.jsonl:1", "e.jsonl", "f.jsonl", "g.jsonl:1", "-gone"} {
		if !strings.Contains(said, name) {
			t.Errorf("%s is not named in %s", name, said)
		}
	}
	for range lines.ReadAll(gone, dir) {
		break
	}
}

// TestAFileThatChangesIsRefused changes a file between listing and reading.
//
//	tests: Source.Items, Source.Stamp
//	behaviour: fails a file that changed, and stamps the new one otherwise
//	anti-test of: TestTwoFoldersOfOneConversation
//	ft:id=karl.lines.read.changed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestAFileThatChangesIsRefused(t *testing.T) {
	t.Parallel()
	one := conversation(t, "c", said("m", 1, "first"))
	longer := one + text(t, "event", said("n", 2, "second"))
	for what, now := range map[string]string{
		"longer": longer, "other": strings.Replace(one, "first", "else", 1),
		"spoilt": "junk\n", "gone": "",
	} {
		dir := put(t, "a.jsonl", one)
		sources, _ := all(dir)
		path := filepath.Join(dir.Path, "a.jsonl")
		err := os.Remove(path)
		if now != "" {
			err = os.WriteFile(path, []byte(now), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := drain(sources[0]); err == nil ||
			!strings.Contains(err.Error(), path) {
			t.Errorf("%s: %v", what, err)
		}
		if again, _ := all(dir); len(again) == 1 &&
			again[0].Stamp == sources[0].Stamp {
			t.Errorf("%s: stamped as before", what)
		}
	}
}

// same matches the item of a key.
func same(key string) func(stream.Item) bool {
	return func(item stream.Item) bool { return item.Key == key }
}

// holds reports that an item holds an event.
func holds(item stream.Item, of *vulturev1.Event) bool {
	return proto.Equal(item.Event, of)
}
