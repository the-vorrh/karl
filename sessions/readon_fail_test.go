// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/karl/stream/streammock"
	"go.uber.org/mock/gomock"
)

var errIndex = errors.New("made up index failure")

// opened is a transcript listed and ready to be read on.
func opened(t *testing.T, body string) (reading, string) {
	t.Helper()
	now := claudeSession(t, []byte(body))
	asked := reading{library: now.library, session: now.session,
		platform: claude}
	return asked, now.session.GetPath()
}

// drained ranges over a read and returns the error that stopped it.
func drained(read stream.Reading) error {
	for _, err := range read.Items {
		if err != nil {
			return err
		}
	}
	return nil
}

// TestAReadOnSaysWhatStoppedIt gives an error for a transcript that is
// gone or cannot be read, and for an index that fails.
//
//	tests: Source
//	behaviour: reports what stops a read that goes on
//	ft:id=karl.sessions.readon.a_read_on_says_what_stopped_it
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestReadInPartsIsReadWhole
//	added: 2026-12-23
func TestAReadOnSaysWhatStoppedIt(t *testing.T) {
	t.Parallel()
	body := spokenLine("made-up-open", 0, "made-up opening")
	gone, path := opened(t, body)
	remove := func() {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	read, err := gone.readOn(t.Context(), nil, memory(t))
	remove()
	if err != nil || drained(read) == nil {
		t.Errorf("removed before reading: %v", err)
	}
	if _, err := gone.readOn(t.Context(), nil, memory(t)); err == nil {
		t.Error("removed before starting: no error")
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	read, err = gone.readOn(t.Context(), nil, memory(t))
	if err != nil || drained(read) == nil {
		t.Errorf("a directory: %v", err)
	}
}

// failingIndex is a mock index that fails to find or to take lines.
func failingIndex(t *testing.T, find, add error) stream.Index {
	t.Helper()
	made := streammock.NewMockIndex(gomock.NewController(t))
	made.EXPECT().Find(gomock.Any(), gomock.Any()).AnyTimes().
		Return(nil, find)
	made.EXPECT().Add(gomock.Any(), gomock.Any()).AnyTimes().Return(add)
	return made
}

// TestAnIndexThatFailsStopsTheRead fails the read when a lookup fails, or
// when the index takes no lines.
//
//	tests: Source
//	behaviour: stops a read whose index fails
//	ft:id=karl.sessions.readon.an_index_that_fails_stops_the_read
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestReadInPartsIsReadWhole
//	added: 2026-12-23
func TestAnIndexThatFailsStopsTheRead(t *testing.T) {
	t.Parallel()
	body := spokenLine("made-up-open", 0, "made-up opening")
	of := &reader{index: memory(t)}
	of.read(t, []byte(body))
	answered := body + made("user", "made-up-result", 4, `"message":`+
		`{"role":"user","content":[{"type":"tool_result",`+
		`"tool_use_id":"made-up-call","content":"ok"}]}`)
	asked, _ := opened(t, answered)
	_, err := asked.readOn(t.Context(), of.state,
		failingIndex(t, errIndex, nil))
	if !errors.Is(err, errIndex) {
		t.Errorf("a lookup that fails: %v", err)
	}
	long, _ := opened(t, exchanges(0, indexBatch/6))
	read, err := long.readOn(t.Context(), nil, failingIndex(t, nil, errIndex))
	if err != nil || !errors.Is(drained(read), errIndex) {
		t.Errorf("an index that takes nothing: %v", err)
	}
}

// TestAReadStoppedEarlySavesNothing stops at the caller's word, whether
// at a turn or a queued message, and reaches nowhere.
//
//	tests: Source
//	behaviour: gives no state from a read that was not ranged to its end
//	ft:id=karl.sessions.readon.a_read_stopped_early_saves_nothing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestReadInPartsIsReadWhole
//	added: 2026-12-23
func TestAReadStoppedEarlySavesNothing(t *testing.T) {
	t.Parallel()
	queued := string(queueLine(t, enqueue, aside, "")) +
		string(queueLine(t, remove, aside, absorbed))
	said := spokenLine("made-up-open", 0, "made-up opening")
	for _, body := range []string{said + queued, queued + said} {
		asked, _ := opened(t, body)
		read, err := asked.readOn(t.Context(), nil, memory(t))
		if err != nil {
			t.Fatal(err)
		}
		for range read.Items {
			break
		}
		if state, lines := read.Reached(); state != nil || lines != nil {
			t.Errorf("reached %q, %d lines", state, len(lines))
		}
	}
}

// TestAFileWithNoWholeLineHasNoState reads a torn first line, and starts
// again next time.
//
//	tests: Source
//	behaviour: saves nothing before a first whole line is there
//	ft:id=karl.sessions.readon.no_whole_line_no_state
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestReadInPartsIsReadWhole
//	added: 2026-12-23
func TestAFileWithNoWholeLineHasNoState(t *testing.T) {
	t.Parallel()
	torn := strings.TrimSuffix(
		spokenLine("made-up-open", 0, "made-up opening"), "\n")
	of := &reader{index: memory(t)}
	if got := of.read(t, []byte(torn)); len(got) == 0 || of.state != nil {
		t.Errorf("%d items, state %q", len(got), of.state)
	}
}

// TestLinesTheIndexHasBeyondTheStateAreNotUsed reads right after a read
// that indexed lines and saved no state.
//
//	tests: Source
//	behaviour: ignores indexed lines past what the saved state covers
//	ft:id=karl.sessions.readon.lines_beyond_the_state_are_not_used
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestReadInPartsIsReadWhole
//	added: 2026-12-23
func TestLinesTheIndexHasBeyondTheStateAreNotUsed(t *testing.T) {
	t.Parallel()
	body := []byte(colliding(false))
	ends := lineEnds(body)
	of := &reader{index: memory(t)}
	parts := of.read(t, body[:ends[0]])
	before := of.state
	of.read(t, body)
	of.state = before
	parts = append(parts, of.read(t, body)...)
	whole := claudeSession(t, body).items(t)
	if got := differ(once(whole), once(parts)); got != "" {
		t.Error(got)
	}
}

// beyond is the length past which the vulture built in reads no line.
const beyond = 16 << 20

// TestALineBeyondTheCapIsReadInPartsAsWhole has a line too long to read
// among others, first and later.
//
//	tests: Source
//	behaviour: reads on past a line too long to read
//	ft:id=karl.sessions.readon.a_line_beyond_the_cap
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestReadInPartsIsReadWhole
//	added: 2026-12-23
func TestALineBeyondTheCapIsReadInPartsAsWhole(t *testing.T) {
	t.Parallel()
	said := spokenLine("made-up-open", 0, "made-up opening")
	over := spokenLine("made-up-over", 1, strings.Repeat("y", beyond))
	fold := made("system", "made-up-fold", 1,
		`"subtype":"compact_boundary"`)
	body := []byte(said + fold + over + said)
	ends := lineEnds(body)
	for _, cut := range ends[:3] {
		got, again := inParts(t, transcript{}, body, []int{cut})
		if got != "" || again != 1 {
			t.Errorf("cut at %d, %d whole: %s", cut, again, got)
		}
	}
}

// TestASpotThatIsNoLongerALineIsStale refuses a place past the file's end,
// or one that does not end a line, and reports a file it cannot read.
//
//	tests: Source
//	behaviour: takes no line from a place that no longer holds one
//	ft:id=karl.sessions.readon.a_spot_that_is_no_longer_a_line
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestReadInPartsIsReadWhole
//	added: 2026-12-23
func TestASpotThatIsNoLongerALineIsStale(t *testing.T) {
	t.Parallel()
	file := strings.NewReader("made\nup\n")
	for _, at := range []spot{{Offset: 5, Length: 9},
		{Offset: 0, Length: 4}, {Offset: 2, Length: 3}} {
		if _, err := lineAt(file, at); !errors.Is(err, errStale) {
			t.Errorf("%v: %v", at, err)
		}
	}
	closed, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = lineAt(closed, spot{Length: 1})
	if err == nil || errors.Is(err, errStale) {
		t.Errorf("a closed file: %v", err)
	}
}
