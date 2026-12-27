// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	google "github.com/the-vorrh/vulture/gemini"
	"github.com/the-vorrh/vulture/generate"
	"github.com/the-vorrh/vulture/generate/database"
	wrote "github.com/the-vorrh/vulture/generate/gemini"
)

// TestBreakingOutStops leaves the loop after one item.
//
//	tests: Source.Items
//	behaviour: yields nothing more once the caller stops
//	ft:id=karl.sessions.source.breaking_out_stops
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestBreakingOutStops(t *testing.T) {
	t.Parallel()
	seen := 0
	from := claudeSession(t, built(t, transcript{}, sessionID))
	from.source().Items(func(stream.Item, error) bool {
		seen++
		return false
	})
	if seen != 1 {
		t.Fatalf("yielded %d times after being told to stop", seen)
	}
}

// TestAnUnreadableSessionNamesItsFile spoils a listed session's file: it
// is removed, a directory takes its place, or it stops being readable part
// way through.
//
//	tests: Source.Items
//	behaviour: names the file when a session cannot be read to its end
//	anti-test of: TestASecondReadingIsTheSame
//	ft:id=karl.sessions.source.an_unreadable_session_names_its_file
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestAnUnreadableSessionNamesItsFile(t *testing.T) {
	t.Parallel()
	packed, _ := zstd.NewWriter(nil)
	for name, spoil := range map[string]struct {
		codex bool
		do    func(path string, body []byte) error
	}{
		"removed": {false, func(path string, _ []byte) error {
			return os.Remove(path)
		}},
		"removed codex": {true, func(path string, _ []byte) error {
			return os.Remove(path)
		}},
		"a directory": {false, func(path string, _ []byte) error {
			return errors.Join(os.Remove(path), os.Mkdir(path, 0o700))
		}},
		// Packed, with what is no frame after it.
		"damaged": {false, func(path string, body []byte) error {
			tail := append(packed.EncodeAll(body, nil), "junk"...)
			return os.WriteFile(path, tail, 0o600)
		}},
	} {
		form := transcript{name: "prose", codex: spoil.codex}
		body := form.render(t, sessionID, generate.Plain(seed))
		from := form.open(t, sessionID, body)
		path := from.session.GetPath()
		if err := spoil.do(path, body); err != nil {
			t.Fatal(err)
		}
		var failed error
		for _, err := range from.source().Items {
			failed = err
		}
		if failed == nil || !strings.Contains(failed.Error(), path) {
			t.Errorf("%s: got %v", name, failed)
		}
	}
}

// TestAboutIsACopy gives the session as listed, and not the caller's own.
//
//	tests: Source
//	behaviour: gives a copy of what the listing says of a session
//	ft:id=karl.sessions.source.about_is_a_copy
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestAboutIsACopy(t *testing.T) {
	t.Parallel()
	from := claudeSession(t, built(t, transcript{}, sessionID))
	about := from.source().Session.About
	about.SetTitle("changed")
	if from.session.GetTitle() == "changed" ||
		about.GetId() != sessionID {
		t.Errorf("about %v", about)
	}
}

// rewound is a Gemini home whose last message was taken back.
func rewound(t *testing.T) listed {
	t.Helper()
	told := database.Scenario{Steps: []database.Step{{Typed: true},
		{Reply: &database.Reply{}}, {Typed: true}}}
	made, err := wrote.Write(t.TempDir(), told,
		wrote.Odd{Seed: 1, Rewound: true})
	if err != nil {
		t.Fatal(err)
	}
	library, err := vulture.OpenHomes(google.At(made.Home))
	if err != nil {
		t.Fatal(err)
	}
	return find(t, library, made.Session)
}

// TestAWithdrawnMessageComesWithItsRecord gives a message taken back, and
// the record that says so on the same line.
//
//	tests: Source
//	behaviour: gives a withdrawn message and the record saying so
//	ft:id=karl.sessions.source.a_withdrawn_message_comes_with_its_record
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=TestARecordIsGivenWhenTheSessionMoves
//	added: 2026-12-22
func TestAWithdrawnMessageComesWithItsRecord(t *testing.T) {
	t.Parallel()
	var marked, said []int64
	for _, each := range rewound(t).items(t) {
		line := citeOf(each.Event).GetLine()
		if each.Event.GetRecord().GetWithdrawn() !=
			vulturev1.Withdrawn_WITHDRAWN_UNSPECIFIED {
			marked = append(marked, line)
		}
		if each.Event.HasTurn() {
			said = append(said, line)
		}
	}
	if len(marked) == 0 {
		t.Fatal("nothing is marked as withdrawn")
	}
	for _, line := range marked {
		if !slices.Contains(said, line) {
			t.Errorf("no turn on line %d", line)
		}
	}
}
