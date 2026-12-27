// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"os"
	"testing"
	"time"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"github.com/the-vorrh/vulture/generate"
)

// later is a file time no generated file has.
var later = time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)

// stampNow lists a session again and returns its stamp.
func stampNow(t *testing.T, of listed) string {
	t.Helper()
	return find(t, of.library, of.session.GetId()).source().Stamp
}

// touch sets a file's time of writing.
func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
}

// TestAStampFollowsTheTranscript reads, touches and appends to a file.
//
//	tests: Source, stamp
//	behaviour: changes a stamp with its file and not with reading
//	ft:id=karl.sessions.stamp.a_stamp_follows_the_transcript
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestATranscriptOutsideTheRootsReadsByItsPath
//	added: 2026-12-22
func TestAStampFollowsTheTranscript(t *testing.T) {
	t.Parallel()
	body := transcript{name: "prose"}.render(t, "", generate.Plain(seed))
	from := claudeSession(t, body)
	first := stampNow(t, from)
	from.items(t)
	if first == "" || stampNow(t, from) != first {
		t.Fatal("reading changed the stamp, or there is none")
	}
	touch(t, from.session.GetPath())
	touched := stampNow(t, from)
	write(t, from.session.GetPath(), append(body, body...))
	touch(t, from.session.GetPath())
	if touched == first || stampNow(t, from) == touched {
		t.Error("a change left the stamp as it was")
	}
}

// TestAStampFollowsTheDatabase reads and then touches each database.
//
//	tests: Source, stamp
//	behaviour: changes a stamp when a database is written
//	ft:id=karl.sessions.stamp.a_stamp_follows_the_database
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestAStampFollowsTheDatabase(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"crush", "opencode", "agy"} {
		from := generatedHome(t, harnesses[name], steps)
		first := from.source().Stamp
		from.items(t)
		if first == "" || stampNow(t, from) != first {
			t.Errorf("%s: reading changed the stamp %q", name, first)
		}
		touch(t, from.session.GetPath())
		if stampNow(t, from) == first {
			t.Errorf("%s: a write left the stamp as it was", name)
		}
	}
}

// TestADatabaseThatCannotBeSeenHasNoStamp names one that is not there.
//
//	tests: stamp
//	behaviour: gives no stamp for a database that is not there
//	anti-test of: TestAStampFollowsTheDatabase
//	ft:id=karl.sessions.stamp.a_database_that_cannot_be_seen_has_no_stamp
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestADatabaseThatCannotBeSeenHasNoStamp(t *testing.T) {
	t.Parallel()
	session := new(vulturev1.Session)
	session.SetPath(t.TempDir() + "/gone.db")
	if got := stamp("crush", session); got != "" {
		t.Errorf("stamp %q", got)
	}
}
