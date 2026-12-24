// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package archive

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

// broken is a file that cannot be read.
type broken struct{ err error }

// ReadAt fails.
func (b broken) ReadAt([]byte, int64) (int, error) { return 0, b.err }

// TestAReadThatFailsPartWayIsRefused gives a whole conversation and then a
// failure in place of the end of the file.
//
//	tests: reading.all, turn.words
//	behaviour: a file that stops reading part way is not taken as whole
//	anti-test of: TestEvent
//	ft:id=karl.archive.parse.read_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAReadThatFailsPartWayIsRefused(t *testing.T) {
	gone := errors.New("made gone")
	from := io.MultiReader(
		strings.NewReader(imported("conv-a", said{"OPERATOR", "x"})),
		iotest.ErrReader(gone))
	r := &reading{file: file{path: "made-up"}}
	err := r.all(bufio.NewReader(from), sha256.New())
	if !errors.Is(err, gone) {
		t.Error(err)
	}
	// And so for a turn read again, which is not to be told as a change.
	if _, err := (turn{size: 4}).words(broken{gone}); !errors.Is(err, gone) {
		t.Error("read again:", err)
	}
}

// TestAnEmptyMessageIsRead puts one turn's header straight under another's,
// and hashes words short and long.
//
//	tests: reading.finish, turn.words, hashed
//	behaviour: a message of no lines reads as no words, and the hash of
//	words is of all of them
//	ft:id=karl.archive.parse.empty_message
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	anti-test of: TestTextSurvives
//	added: 2026-12-23
func TestAnEmptyMessageIsRead(t *testing.T) {
	one := strings.Replace(imported("conv-a", said{"assistant", "after"}),
		"### ", "### 2020-01-02T03:04:05  OPERATOR\n### ", 1)
	got := only(t, "01-window.md", one)
	if len(got) != 2 || words(t, got[0]) != "" ||
		words(t, got[1]) != "after" {
		t.Error(got)
	}
	for _, text := range []string{"x", strings.Repeat("y", 8<<10+1)} {
		if hashed(text) != sha256.Sum256([]byte(text)) {
			t.Error("not the hash of all", len(text), "bytes")
		}
	}
}

// TestEarliestIsByTimeThenKey chooses between turns waiting to go.
//
//	tests: earliest
//	behaviour: the earlier time goes first, then the smaller key, and of
//	one key the first copy
//	ft:id=karl.archive.merge.earliest
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestParts
//	added: 2026-12-23
func TestEarliestIsByTimeThenKey(t *testing.T) {
	at := func(key string, second int, line int64) keyed {
		when := time.Unix(int64(second), 0)
		return keyed{key, turn{time: when, line: line}}
	}
	for _, c := range []struct {
		among []keyed
		want  int64
	}{
		{[]keyed{at("a", 2, 1), at("b", 1, 2)}, 2},
		{[]keyed{at("b", 1, 1), at("a", 2, 2)}, 1},
		{[]keyed{at("b", 1, 1), at("a", 1, 2), at("c", 1, 3)}, 2},
		{[]keyed{at("a", 1, 1), at("a", 1, 2)}, 1},
	} {
		if got := earliest(c.among); got.turn.line != c.want {
			t.Errorf("of %v took line %d, not %d",
				c.among, got.turn.line, c.want)
		}
	}
}

// TestAFileIsOpenedOnce asks twice for the file a turn is in.
//
//	tests: opened.at
//	behaviour: a file read many times is opened once
//	ft:id=karl.archive.conversation.opened_once
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	anti-test of: TestItemsAreReadAgain
//	added: 2026-12-23
func TestAFileIsOpenedOnce(t *testing.T) {
	path := put(t, t.TempDir(), "01-window.md", "x") + "/01-window.md"
	all := opened{}
	defer all.close()
	first, err := all.at(path)
	again, bad := all.at(path)
	if err != nil || bad != nil || first != again {
		t.Error("opened twice", err, bad)
	}
}

// TestATurnWaitsForAllItsCopies has one copy say something earlier that the
// other says only after a later message.
//
//	tests: merge, merging.next
//	behaviour: a turn waits until every copy that has it reaches it
//	ft:id=karl.archive.merge.waits
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	anti-test of: TestOverlap
//	added: 2026-12-23
func TestATurnWaitsForAllItsCopies(t *testing.T) {
	dirs := []Dir{copied(t, "", timed("conv-a", 5)),
		copied(t, "", timed("conv-a", 9, 5))}
	got := minutes(t, joined(t, dirs...), dirs...)
	if !slices.Equal(got, []string{"9", "5"}) {
		t.Error(got)
	}
}
