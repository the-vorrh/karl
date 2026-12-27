// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"bytes"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	projects "github.com/the-vorrh/vulture/claude"
	"github.com/the-vorrh/vulture/generate"
	"google.golang.org/protobuf/proto"
)

// alike reports whether two items are the same in every way.
func alike(a, b stream.Item) bool {
	return a.Key == b.Key && a.Position == b.Position &&
		a.Time.Equal(b.Time) && proto.Equal(a.Event, b.Event)
}

// TestASecondReadingIsTheSame reads each session twice, and finds its keys
// distinct.
//
//	tests: Source
//	behaviour: reads alike twice, with every key distinct
//	ft:id=karl.sessions.key.a_second_reading_is_the_same
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestASecondReadingIsTheSame(t *testing.T) {
	t.Parallel()
	for name, from := range everyRead(t) {
		first, second := from.read, from.again
		if !slices.EqualFunc(first, second, alike) || len(first) == 0 {
			t.Errorf("%s: read %d, then %d", name, len(first),
				len(second))
		}
		found := keys(first)
		slices.Sort(found)
		if len(slices.Compact(found)) != len(first) {
			t.Errorf("%s: a key repeats", name)
		}
	}
}

// cuts returns the lengths to read a transcript at: after each line, and
// half way into the next. The first line is kept whole, since a transcript
// is recognised by it.
func cuts(body []byte) []int {
	var made []int
	start := 0
	for line := range bytes.Lines(body) {
		if start > 0 {
			made = append(made, start, start+len(line)/2)
		}
		start += len(line)
	}
	return made
}

// grows reads a transcript at every cut, and finds each reading the start
// of the whole one, with the session keyed alike.
func grows(t *testing.T, form transcript, name string, body []byte) {
	t.Helper()
	from := form.open(t, sessionID, body)
	whole, key := from.items(t), from.source().Session.Key
	for _, cut := range cuts(body) {
		from := form.open(t, sessionID, body[:cut])
		part := from.items(t)
		same := len(part) <= len(whole) &&
			from.source().Session.Key == key &&
			slices.EqualFunc(part, whole[:len(part)], alike)
		if !same {
			t.Fatalf("%+v %s cut at %d changed", form, name, cut)
		}
	}
}

// TestALongerFileOnlyAppends reads every line prefix of every transcript,
// and each cut part way into a line.
//
//	tests: Source
//	behaviour: only appends as a transcript file grows
//	ft:id=karl.sessions.key.a_longer_file_only_appends
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAKeyFollowsTheWordsNotTheLine
//	added: 2026-12-22
func TestALongerFileOnlyAppends(t *testing.T) {
	t.Parallel()
	for _, form := range forms {
		for name, body := range bodies(t, form, sessionID) {
			label := fmt.Sprintf("%s %v %v", name, form.codex, form.legacy)
			t.Run(label, func(t *testing.T) {
				t.Parallel()
				grows(t, form, name, body)
			})
		}
	}
}

// TestALongerDatabaseOnlyAppends writes each session a step at a time.
//
//	tests: Source
//	behaviour: only appends as a database session grows
//	ft:id=karl.sessions.key.a_longer_database_only_appends
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAKeyFollowsTheWordsNotTheLine
//	added: 2026-12-22
func TestALongerDatabaseOnlyAppends(t *testing.T) {
	t.Parallel()
	every := everyRead(t)
	for name, write := range harnesses {
		whole := keys(every[name].read)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			shorter(t, write, whole)
		})
	}
}

// shorter reads a session written at each number of steps short of all.
func shorter(t *testing.T, write written, whole []string) {
	t.Helper()
	for count := range len(steps) {
		got := keys(generatedHome(t, write, steps[:count]).items(t))
		if len(got) > len(whole) || !slices.Equal(got, whole[:len(got)]) {
			t.Errorf("%d steps changed keys", count)
		}
	}
}

// noted reads a session and returns its items and the findings noted.
func noted(t *testing.T, from listed) ([]stream.Item,
	[]vulturev1.FindingKind) {
	t.Helper()
	var kinds []vulturev1.FindingKind
	note := func(found *vulturev1.Finding) {
		kinds = append(kinds, found.GetKind())
	}
	var items []stream.Item
	source := Source(from.library, from.session, note)
	for item, err := range source.Items {
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, item)
	}
	return items, kinds
}

// TestATornEndIsPickedUpNextTime reads a file part way through its last
// line, then whole.
//
//	tests: Source
//	behaviour: notes a torn last line and gives it once whole
//	ft:id=karl.sessions.key.a_torn_end_is_picked_up_next_time
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestATornEndIsPickedUpNextTime(t *testing.T) {
	t.Parallel()
	body, _ := prose(t)
	cut := body[:len(body)-20]
	part, found := noted(t, claudeSession(t, cut))
	whole := claudeSession(t, body).items(t)
	torn := vulturev1.FindingKind_FINDING_KIND_TORN
	if !slices.Contains(found, torn) {
		t.Errorf("no torn line among %v", found)
	}
	if len(turns(part)) != 1 || len(turns(whole)) != 2 ||
		!slices.EqualFunc(part, whole[:len(part)], alike) {
		t.Errorf("%d items, then %d", len(part), len(whole))
	}
}

// shared counts the keys two readings both have, and how many of the first
// are of events whose record has an id of its own.
func shared(first, second []stream.Item) (both, identified int) {
	found := keys(second)
	for _, each := range first {
		if slices.Contains(found, each.Key) {
			both++
		}
		cited := citeOf(each.Event)
		if cited.GetRecord() != "" {
			identified++
		}
	}
	return both, identified
}

// forked rewrites a transcript's records as the fork's own, as a harness
// that does not keep the source's session id would.
func forked(body []byte, id string) []byte {
	from := claudeRecordSession(body)
	return bytes.ReplaceAll(body, []byte(from), []byte(id))
}

// claudeRecordSession is the session id a transcript's records name.
func claudeRecordSession(body []byte) string {
	_, rest, _ := bytes.Cut(body, []byte(`"sessionId":"`))
	id, _, _ := bytes.Cut(rest, []byte(`"`))
	return string(id)
}

// TestAForkKeepsItsSourcesKeys reads a transcript and its copy under
// another id, with its records left alone and rewritten.
//
//	tests: Source
//	behaviour: keeps event keys in a fork, under another session key
//	ft:id=karl.sessions.key.a_fork_keeps_its_sources_keys
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAKeyFollowsTheWordsNotTheLine
//	added: 2026-12-22
func TestAForkKeepsItsSourcesKeys(t *testing.T) {
	t.Parallel()
	fork := generate.SessionID(seed + 1)
	body := built(t, transcript{}, sessionID)
	source := claudeSession(t, body)
	first := source.items(t)
	for _, copied := range [][]byte{body, forked(body, fork)} {
		from := transcript{}.open(t, fork, copied)
		both, identified := shared(first, from.items(t))
		if both < identified || identified == 0 {
			t.Errorf("%d keys shared of %d records' events", both,
				identified)
		}
		if from.source().Session.Key == source.source().Session.Key {
			t.Error("the fork is the same session")
		}
	}
}

// reply is a result event of a call made at a record, with content.
func reply(line int64, record, asked, content string) *vulturev1.Event {
	cite, call := new(vulturev1.Cite), new(vulturev1.Cite)
	cite.SetLine(line)
	cite.SetRecord(record)
	call.SetRecord(asked)
	event := resultSaying(content)
	event.GetResult().SetCite(cite)
	event.GetResult().SetCall(call)
	event.GetResult().SetCallId("call-one")
	return event
}

// TestAMovedGeminiResultKeepsItsKey names a result by the call it answers,
// whatever message it is read from and however it is worded there.
//
//	tests: chooser.key
//	behaviour: keys a moved result by the call it answers
//	ft:id=karl.sessions.key.a_moved_gemini_result_keeps_its_key
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestAMovedGeminiResultKeepsItsKey(t *testing.T) {
	t.Parallel()
	before := newChooser(gemini, "made-up").key(
		reply(1, "asked", "asked", `"one"`))
	after := newChooser(gemini, "made-up").key(
		reply(2, "answer", "asked", `["one"]`))
	if before != after {
		t.Error("the result was renamed")
	}
}

// TestAKeyFollowsTheWordsNotTheLine tells a row rewritten apart from the
// same words cited elsewhere.
//
//	tests: chooser.key, content
//	behaviour: keys by the words and not the line they are on
//	ft:id=karl.sessions.key.a_key_follows_the_words_not_the_line
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAKeyIgnoresWhereACiteSays
//	added: 2026-12-22
func TestAKeyFollowsTheWordsNotTheLine(t *testing.T) {
	t.Parallel()
	name := func(line int64, words string) string {
		return newChooser("crush", "made-up").key(
			reply(line, "row", "", words))
	}
	first, again, changed := name(1, `"a"`), name(2, `"a"`), name(1, `"b"`)
	if first != again || first == changed {
		t.Error("a key does not follow the words")
	}
	if content(reply(1, "row", "x", `"a"`)) !=
		content(reply(9, "other", "y", `"a"`)) {
		t.Error("where it was cited went into what it says")
	}
}

// sources reads every session under a Claude Code root that has an id.
func sources(t *testing.T, library *vulture.Library,
	id string) []listed {
	t.Helper()
	var made []listed
	answers := library.Sessions().List(t.Context(), nil)
	for answer, err := range answers {
		if err != nil {
			t.Fatal(err)
		}
		if session := answer.GetSession(); session.GetId() == id {
			made = append(made, listed{library, session})
		}
	}
	return made
}

// claudeRoot opens a Claude Code root.
func claudeRoot(t *testing.T, root string) *vulture.Library {
	t.Helper()
	library, err := vulture.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return library
}

// TestOneIDInTwoProjectsIsTwoSessions files two sessions under one id, one
// begun a year before the other.
//
//	tests: Source
//	behaviour: tells apart two sessions that share an id
//	anti-test of: TestTwoClaudeCopiesAreOneSession
//	ft:id=karl.sessions.key.one_id_in_two_projects_is_two_sessions
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestOneIDInTwoProjectsIsTwoSessions(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	body, _ := prose(t)
	earlier := bytes.ReplaceAll(body, []byte(`"timestamp":"2026-`),
		[]byte(`"timestamp":"2025-`))
	write(t, filepath.Join(root, "-one", sessionID+".jsonl"), body)
	write(t, filepath.Join(root, "-two", sessionID+".jsonl"), earlier)
	got := sources(t, claudeRoot(t, root), sessionID)
	if len(got) != 2 ||
		got[0].source().Session.Key == got[1].source().Session.Key {
		t.Fatalf("got %+v", got)
	}
}

// TestRepeatedSubagentIDsAreTwoSessions puts one subagent id under two
// sessions of one project.
//
//	tests: Source
//	behaviour: tells apart one subagent id under two parents
//	anti-test of: TestTwoCodexCopiesAreOneSession
//	ft:id=karl.sessions.key.repeated_subagent_i_ds_are_two_sessions
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestRepeatedSubagentIDsAreTwoSessions(t *testing.T) {
	t.Parallel()
	root, child := t.TempDir(), "agent-c0de1"
	body, _ := prose(t)
	parents := []string{generate.SessionID(1), generate.SessionID(2)}
	for _, parent := range parents {
		write(t, filepath.Join(root, "-one", parent, "subagents",
			child+".jsonl"), body)
	}
	var keyed, found []string
	for _, each := range sources(t, claudeRoot(t, root), child) {
		session := each.source().Session
		keyed = append(keyed, session.Key)
		found = append(found, session.About.GetParentSession())
	}
	slices.Sort(found)
	slices.Sort(parents)
	if len(keyed) != 2 || keyed[0] == keyed[1] ||
		!slices.Equal(found, parents) {
		t.Fatalf("keys %q, parents %q", keyed, found)
	}
}

// oneSession checks two copies are one session, the shorter's items the
// start of the longer's.
func oneSession(t *testing.T, got []listed) {
	t.Helper()
	if len(got) != 2 {
		t.Fatalf("listed %d times", len(got))
	}
	first, second := got[0].source(), got[1].source()
	short, long := got[0].items(t), got[1].items(t)
	if len(short) > len(long) {
		short, long = long, short
	}
	if first.Session.Key != second.Session.Key ||
		first.Stamp == second.Stamp || first.Origin == second.Origin {
		t.Errorf("%+v and %+v", first, second)
	}
	if len(short) == 0 || len(short) == len(long) ||
		!slices.Equal(keys(short), keys(long[:len(short)])) {
		t.Errorf("%d and %d items", len(short), len(long))
	}
}

// shortened is the first half of a transcript's lines.
func shortened(body []byte) []byte {
	all := bytes.SplitAfter(body, []byte("\n"))
	return bytes.Join(all[:len(all)/2], nil)
}

// TestTwoClaudeCopiesAreOneSession files a session under one projects
// directory and a shorter copy under another.
//
//	tests: Source
//	behaviour: keys two copies of a Claude session as one
//	ft:id=karl.sessions.key.two_claude_copies_are_one_session
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestTwoClaudeCopiesAreOneSession(t *testing.T) {
	t.Parallel()
	full, part := t.TempDir(), t.TempDir()
	body := built(t, transcript{}, sessionID)
	write(t, filepath.Join(full, "-made-up", sessionID+".jsonl"), body)
	write(t, filepath.Join(part, "-elsewhere", sessionID+".jsonl"),
		shortened(body))
	library, err := vulture.OpenHomes(projects.At(full), projects.At(part))
	if err != nil {
		t.Fatal(err)
	}
	oneSession(t, sources(t, library, sessionID))
}

// TestTwoCodexCopiesAreOneSession files a rollout as live and a shorter
// copy as archived.
//
//	tests: Source
//	behaviour: keys a live and an archived rollout as one
//	ft:id=karl.sessions.key.two_codex_copies_are_one_session
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestTwoCodexCopiesAreOneSession(t *testing.T) {
	t.Parallel()
	root, from := t.TempDir(), transcript{name: "tools", codex: true}
	body := from.render(t, sessionID, generate.Plain(seed))
	path := from.place(root, sessionID)
	write(t, path, body)
	write(t, filepath.Join(root, "archived_sessions",
		filepath.Base(path)), shortened(body))
	library, err := vulture.OpenCodex(root)
	if err != nil {
		t.Fatal(err)
	}
	oneSession(t, sources(t, library, sessionID))
}

// rollout reads the session of a rollout written plain or compressed.
func rollout(t *testing.T, packed bool) stream.Session {
	t.Helper()
	body, err := generate.Rollout("prose", sessionID,
		generate.Plain(seed), generate.Form{Compressed: packed})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := transcript{codex: true}.place(root, sessionID)
	if packed {
		path += ".zst"
	}
	write(t, path, body)
	library, err := vulture.OpenCodex(root)
	if err != nil {
		t.Fatal(err)
	}
	return find(t, library, sessionID).source().Session
}

// TestACompressedRolloutIsTheSameSession reads a thread's file before and
// after it is compressed.
//
//	tests: Source
//	behaviour: keeps a session's key when its file is compressed
//	ft:id=karl.sessions.key.a_compressed_rollout_is_the_same_session
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestACompressedRolloutIsTheSameSession(t *testing.T) {
	t.Parallel()
	if a, b := rollout(t, false), rollout(t, true); a.Key != b.Key {
		t.Errorf("keys %q and %q", a.Key, b.Key)
	}
}

// TestATranscriptOutsideTheRootsReadsByItsPath hands Source a session made
// by hand for a file no listing gives.
//
//	tests: Source
//	behaviour: reads an unlisted file by path, with no stamp
//	ft:id=karl.sessions.key.a_transcript_outside_the_roots_reads_by_its_path
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=TestAStampFollowsTheTranscript
//	added: 2026-12-22
func TestATranscriptOutsideTheRootsReadsByItsPath(t *testing.T) {
	t.Parallel()
	body := built(t, transcript{}, sessionID)
	from := claudeSession(t, body)
	loose := filepath.Join(t.TempDir(), "kept-aside.jsonl")
	write(t, loose, body)
	made := new(vulturev1.Session)
	made.SetId(sessionID)
	made.SetPath(loose)
	byHand := listed{from.library, made}
	source := byHand.source()
	if source.Session.Key != from.source().Session.Key ||
		source.Stamp != "" || source.Origin != loose {
		t.Errorf("%+v", source)
	}
	if !slices.Equal(keys(byHand.items(t)), keys(from.items(t))) {
		t.Error("its keys differ")
	}
}

// TestResultsOfTwoCallsKeepTwoKeys tells apart the same words answering two
// calls.
//
//	tests: chooser.key
//	behaviour: keys the results of two calls apart
//	anti-test of: TestAMovedGeminiResultKeepsItsKey
//	ft:id=karl.sessions.key.results_of_two_calls_keep_two_keys
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestResultsOfTwoCallsKeepTwoKeys(t *testing.T) {
	t.Parallel()
	one := newChooser(gemini, "made-up").key(
		reply(1, "asked", "asked", `"one"`))
	other := newChooser(gemini, "made-up").key(
		reply(1, "asked", "asked-again", `"one"`))
	if one == other {
		t.Error("two calls' results share a key")
	}
}

// TestTwoRolloutsOfAThreadAreTwoSessions files one thread's rollout under
// two names, as a thread taken up again is.
//
//	tests: Source
//	behaviour: keys two rollouts of one thread as two sessions
//	anti-test of: TestACompressedRolloutIsTheSameSession
//	ft:id=karl.sessions.key.two_rollouts_of_a_thread
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestTwoRolloutsOfAThreadAreTwoSessions(t *testing.T) {
	t.Parallel()
	root, from := t.TempDir(), transcript{name: "prose", codex: true}
	body := from.render(t, sessionID, generate.Plain(seed))
	path := from.place(root, sessionID)
	write(t, path, body)
	later := strings.Replace(path, "T09-00-00", "T10-00-00", 1)
	write(t, later, body)
	library, err := vulture.OpenCodex(root)
	if err != nil {
		t.Fatal(err)
	}
	got := sources(t, library, sessionID)
	if len(got) != 2 ||
		got[0].source().Session.Key == got[1].source().Session.Key {
		t.Fatalf("got %d, path %s and %s", len(got), path, later)
	}
}

// loosely is the key of a session made by hand for a path.
func loosely(library *vulture.Library, path string) string {
	made := new(vulturev1.Session)
	made.SetId(sessionID)
	made.SetPath(path)
	return Source(library, made, nil).Session.Key
}

// TestAnUnreadableTranscriptIsKeyedByItsPath has nothing else to go by. A
// directory stands in for a file that cannot be read.
//
//	tests: Source
//	behaviour: keys a transcript that cannot be read by its path
//	ft:id=karl.sessions.key.unreadable_keyed_by_path
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestAnUnreadableTranscriptIsKeyedByItsPath(t *testing.T) {
	t.Parallel()
	library := claudeSession(t, built(t, transcript{}, sessionID)).library
	one, two := t.TempDir(), t.TempDir()
	first, again := loosely(library, one), loosely(library, one)
	if first != again || first == loosely(library, two) {

		t.Error("the path does not name it")
	}
}

// TestATornFirstLineDoesNotIdentify is still being written, and will say
// something else when whole, so the path names the session meanwhile.
//
//	tests: Source
//	behaviour: takes no identity from a torn first line
//	ft:id=karl.sessions.key.torn_first_line_does_not_identify
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestATornFirstLineDoesNotIdentify(t *testing.T) {
	t.Parallel()
	library := claudeSession(t, built(t, transcript{}, sessionID)).library
	one := filepath.Join(t.TempDir(), "one.jsonl")
	two := filepath.Join(t.TempDir(), "two.jsonl")
	for _, path := range []string{one, two} {
		write(t, path, []byte(`{"type":"user","message`))
	}
	if loosely(library, one) == loosely(library, two) {
		t.Error("the torn line was taken for an identity")
	}
}

// TestAGrowingOverlongFirstLineKeepsItsKey has a first line past the most
// vulture reads, which grows between two readings.
//
//	tests: Source
//	behaviour: keys a session the same while its overlong first line grows
//	ft:id=karl.sessions.key.overlong_first_line
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-by=TestAKeyFollowsTheWordsNotTheLine
//	added: 2026-12-23
func TestAGrowingOverlongFirstLineKeepsItsKey(t *testing.T) {
	t.Parallel()
	rest := built(t, transcript{}, sessionID)
	long := strings.Repeat("x", 16<<20+1)
	var keys []string
	for _, more := range []string{"", "and more"} {
		body := join([]byte(long+more+"\n"), rest)
		keys = append(keys, claudeSession(t, body).source().Session.Key)
	}
	plain := claudeSession(t, rest).source().Session.Key
	if keys[0] != keys[1] || keys[0] == plain {
		t.Errorf("got %q and %q, without the line %q", keys[0], keys[1],
			plain)
	}
}
