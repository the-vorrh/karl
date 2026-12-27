// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package archive

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"pgregory.net/rapid"
)

// said is one made-up message to be written into a file.
type said struct{ speaker, text string }

// imported writes a file the way the importer does.
func imported(id string, turns ...said) string {
	var b strings.Builder
	b.WriteString("<!-- window 1 (2020-01-02T03:04:05Z -- " +
		"2020-01-02T03:05:00Z): ChatGPT conversation " + id +
		", the branch ChatGPT showed.\n" +
		"     Branches not taken: none. -->\n\n# A made-up title\n\n")
	for _, s := range turns {
		b.WriteString("### 2020-01-02T03:04:05  " + s.speaker + "\n\n")
		b.WriteString(s.text + "\n\n")
	}
	return b.String()
}

// live is the start of a file from a live session.
const live = "<!-- window 1: everything said between compaction 0 and 1 " +
	"(made up) -->\n\n### 2020-01-02T03:04:05  OPERATOR\n\nhello\n"

// put writes files, given as name and content pairs, into a directory.
func put(t testing.TB, dir string, pairs ...string) string {
	t.Helper()
	for i := 0; i < len(pairs); i += 2 {
		path := filepath.Join(dir, pairs[i])
		if err := os.WriteFile(path, []byte(pairs[i+1]), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// all drains Read into its sources and its errors.
func all(dir string) (sources []stream.Source, errs []error) {
	for s, err := range Read(dir, "made-up") {
		if err != nil {
			errs = append(errs, err)
			continue
		}
		sources = append(sources, s)
	}
	return sources, errs
}

// items drains a source, which must not fail.
func items(t testing.TB, s stream.Source) (got []stream.Item) {
	t.Helper()
	for item, err := range s.Items {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, item)
	}
	return got
}

// turns drains a source and keeps only its turns.
func turns(t testing.TB, s stream.Source) (got []stream.Item) {
	t.Helper()
	return slices.DeleteFunc(items(t, s), func(i stream.Item) bool {
		return !i.Event.HasTurn()
	})
}

// words is what a turn says, which must be one text.
func words(t testing.TB, i stream.Item) string {
	t.Helper()
	texts := i.Event.GetTurn().GetTexts()
	if len(texts) != 1 {
		t.Fatalf("got %d texts", len(texts))
	}
	return texts[0]
}

// only reads a directory that must hold one good conversation.
func only(t testing.TB, pairs ...string) []stream.Item {
	t.Helper()
	got, errs := all(put(t, t.TempDir(), pairs...))
	if len(errs) != 0 || len(got) != 1 {
		t.Fatalf("got %d sources, errors %v", len(got), errs)
	}
	return turns(t, got[0])
}

// keys lists the keys of some events.
func keys(found []stream.Item) (got []string) {
	for _, i := range found {
		got = append(got, i.Key)
	}
	return got
}

// TestSession checks the session, the agent's name and the title.
//
//	tests: Read
//	behaviour: gives the session, its title and the agent's name
//	ft:id=karl.archive.archive.session
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestSession(t *testing.T) {
	got, errs := all(put(t, t.TempDir(), "01-window.md",
		imported("conv-a", said{"OPERATOR", "question"})))
	if len(errs) != 0 || len(got) != 1 {
		t.Fatalf("got %d sources, errors %v", len(got), errs)
	}
	s := got[0].Session
	if s.Key != "chatgpt:conv-a" || s.Platform != "chatgpt" ||
		s.About.GetId() != "conv-a" || s.About.HasFormat() ||
		s.About.GetTitle() != "A made-up title" || got[0].Origin != "" {
		t.Fatalf("got %+v", got[0])
	}
	found := items(t, got[0])
	name := found[0].Event.GetName()
	if len(found) != 2 || name.GetText() != "made-up" ||
		name.GetKind() != vulturev1.NameKind_NAME_KIND_AGENT ||
		name.GetCite().GetSession() != "conv-a" || found[0].Position != 1 ||
		found[0].Key == "" || found[1].Position != 2 {
		t.Fatalf("got %v", found)
	}
}

// wanted is the event a turn of these words should be.
func wanted(
	role vulturev1.Role, kind vulturev1.TurnKind, line int64, text string,
) *vulturev1.Event {
	cite := &vulturev1.Cite{}
	cite.SetSession("conv-a")
	cite.SetLine(line)
	at := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	return vulturev1.Event_builder{Turn: vulturev1.Turn_builder{
		Cite: cite, Role: &role, Kind: &kind, Texts: []string{text},
		Time: timestamppb.New(at),
	}.Build()}.Build()
}

// TestEvent checks the whole of each turn's event and its place.
//
//	tests: Read
//	behaviour: gives each turn as one exact vulture event at its place
//	ft:id=karl.archive.archive.event
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestEvent(t *testing.T) {
	got := only(t, "01-window.md", imported("conv-a",
		said{"OPERATOR", "question"}, said{"assistant", "answer"}))
	question := wanted(vulturev1.Role_ROLE_USER,
		vulturev1.TurnKind_TURN_KIND_TYPED, 6, "question")
	answer := wanted(vulturev1.Role_ROLE_ASSISTANT,
		vulturev1.TurnKind_TURN_KIND_PLAIN, 10, "answer")
	if len(got) != 2 || !proto.Equal(got[0].Event, question) ||
		!proto.Equal(got[1].Event, answer) || got[1].Position != 3 ||
		!got[1].Time.Equal(answer.GetTurn().GetTime().AsTime()) ||
		got[1].Medium != "" {
		t.Fatalf("got %v", got)
	}
}

// TestNoNames checks that an empty name or title is not given.
//
//	tests: Read
//	behaviour: gives no name or title where there is none
//	anti-test of: TestSession
//	ft:id=karl.archive.archive.no_names
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestNoNames(t *testing.T) {
	content := strings.Replace(imported("conv-a", said{"OPERATOR", "x"}),
		"# A made-up title\n", "", 1)
	dir := put(t, t.TempDir(), "01-window.md", content)
	got, errs := all(dir)
	got = append(got, sourcesOf(dir, "")...)
	if len(errs) != 0 || len(got) != 2 {
		t.Fatalf("got %d sources, errors %v", len(got), errs)
	}
	found := items(t, got[1])
	if len(found) != 1 || got[1].Session.About.HasTitle() {
		t.Fatalf("got %v", found)
	}
}

// sourcesOf is what Read gives of a sound directory for an agent.
func sourcesOf(dir, called string) (got []stream.Source) {
	for s, err := range Read(dir, called) {
		if err == nil {
			got = append(got, s)
		}
	}
	return got
}

// TestNotText refuses what an event cannot hold, naming file and line.
//
//	tests: Read
//	behaviour: refuses text that is not utf-8, naming file and line
//	anti-test of: TestTextSurvives
//	ft:id=karl.archive.archive.not_text
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestNotText(t *testing.T) {
	one := imported("conv-a", said{"OPERATOR", "x"})
	two := imported("conv-a", said{"OPERATOR", "x"}, said{"assistant", "y"})
	for where, content := range map[string]string{
		":6: ": strings.Replace(one, "\nx\n", "\nx\xff\n", 1),
		// Found as the next turn begins, and not at the end.
		":6: words": strings.Replace(two, "\nx\n", "\nx\xfe\n", 1),
		":4: ":      strings.Replace(one, "made-up title", "\xff", 1),
		":1: ":      strings.Replace(one, "conv-a", "conv\xff", 1),
	} {
		got, errs := all(put(t, t.TempDir(), "01-window.md", content))
		if len(got) != 0 || len(errs) != 1 ||
			!strings.Contains(errs[0].Error(), "01-window.md"+where) {
			t.Errorf("%s: got %v, errors %v", where, got, errs)
		}
	}
	dir := put(t, t.TempDir(), "01-window.md", one)
	failed := 0
	for s, err := range Read(dir, "\xff") {
		if err == nil {
			t.Fatalf("accepted %+v", s)
		}
		failed++
	}
	if failed != 1 {
		t.Fatalf("got %d errors", failed)
	}
}

// same tells whether two items are alike.
func same(a, b stream.Item) bool {
	return a.Key == b.Key && a.Position == b.Position &&
		proto.Equal(a.Event, b.Event)
}

// lines are pieces of messages, chosen to look like the format itself.
var lines = []string{
	"", "words", "  indented  ", "```", "### Explanation", "# heading",
	"-->", "<!-- window 2 -->", "### 2020-01-02T03:04:05 assistant",
	"### 2020-01-02T03:04:05  assistant ", "### 2020-01-02  OPERATOR",
	"\t", "trailing\r",
}

// TestTextSurvives writes arbitrary messages and reads them back unchanged,
// each under a key of its own even when two are alike.
//
//	tests: Read
//	behaviour: gives any message's words back unchanged, under its own key
//	ft:id=karl.archive.archive.text_survives
//	ft:role=property
//	ft:inputs=seeded-rng:rapid
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestTextSurvives(t *testing.T) {
	message := rapid.Custom(func(r *rapid.T) said {
		parts := rapid.SliceOf(rapid.SampledFrom(lines)).Draw(r, "lines")
		who := rapid.SampledFrom([]string{"OPERATOR", "assistant"})
		return said{who.Draw(r, "who"), strings.Join(parts, "\n")}
	})
	rapid.Check(t, func(r *rapid.T) {
		want := rapid.SliceOf(message).Draw(r, "turns")
		got := only(t, "01-window.md", imported("conv-a", want...))
		unique := slices.Compact(slices.Sorted(slices.Values(keys(got))))
		if len(got) != len(want) || len(unique) != len(want) {
			r.Fatalf("got %d events, %d keys", len(got), len(unique))
		}
		for i := range want {
			if words(t, got[i]) != want[i].text {
				r.Fatalf("got %q want %q", words(t, got[i]), want[i].text)
			}
		}
	})
}

// TestKeys checks that a turn keeps its key when others come and go, and
// gets a new one when its words, speaker or time change.
//
//	tests: Read
//	behaviour: keeps a turn's key unless its words, speaker or time change
//	ft:id=karl.archive.archive.keys
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestKeys(t *testing.T) {
	kept := said{"assistant", "kept"}
	before := only(t, "01-window.md", imported("conv-a", kept, kept))
	after := only(t, "07-window.md", imported("conv-a",
		said{"OPERATOR", "new"}, kept, said{"OPERATOR", "new"}, kept))
	got := keys(after)
	if !slices.Equal(keys(before), []string{got[1], got[3]}) {
		t.Fatalf("got %v then %v", keys(before), got)
	}
	// A key that changes stores every event a second time.
	const stem = "chatgpt:conv-a:2020-01-02T03:04:05:ROLE_ASSISTANT:" +
		"79f076abdd19a752db7267bfff2f9022161d120dea919fdaca2ffdfc24ca8c96"
	if !slices.Equal(keys(before), []string{stem + ":1", stem + ":2"}) {
		t.Error("keys of old have changed:", keys(before))
	}
	one := imported("conv-a", kept)
	for _, changed := range []string{
		imported("conv-a", said{"assistant", "kept "}),
		imported("conv-a", said{"OPERATOR", "kept"}),
		imported("conv-b", kept),
		strings.Replace(one, "05  assistant", "06  assistant", 1),
	} {
		if k := keys(only(t, "01-window.md", changed)); k[0] == got[1] {
			t.Errorf("key kept for %q", changed)
		}
	}
}

// TestSplit checks numeric order and a conversation in several files, with
// another between them.
//
//	tests: Read
//	behaviour: joins a conversation across files in number order
//	ft:id=karl.archive.archive.split
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=TestBroken
//	added: 2026-12-22
func TestSplit(t *testing.T) {
	got, errs := all(put(t, t.TempDir(),
		"100-window.md", imported("conv-a", said{"assistant", "two"}),
		"99-window.md", imported("conv-a", said{"OPERATOR", "one"}),
		"101-window.md", imported("conv-b"),
		"100000-window.md", imported("conv-a", said{"OPERATOR", "three"})))
	if len(errs) != 0 || len(got) != 2 || got[0].Session.About.GetId() != "conv-a" {
		t.Fatalf("got %+v, errors %v", got, errs)
	}
	var spoken []string
	for i, item := range turns(t, got[0]) {
		spoken = append(spoken, words(t, item))
		if item.Position != int64(i+2) {
			t.Fatalf("got position %d", item.Position)
		}
	}
	if !slices.Equal(spoken, []string{"one", "two", "three"}) {
		t.Fatalf("got %v", spoken)
	}
}

// TestOneNumber checks two spellings of a number, taken in name order.
//
//	tests: Read
//	behaviour: takes two spellings of one file number in name order
//	ft:id=karl.archive.archive.one_number
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=TestSkipped
//	added: 2026-12-22
func TestOneNumber(t *testing.T) {
	got := only(t,
		"01-window.md", imported("conv-a", said{"OPERATOR", "second"}),
		"001-window.md", imported("conv-a", said{"OPERATOR", "first"}))
	if len(got) != 2 || words(t, got[0]) != "first" ||
		got[1].Event.GetTurn().GetCite().GetLine() != 6 {
		t.Fatalf("got %+v", got)
	}
}

// TestSkipped checks what yields nothing without being an error.
//
//	tests: Read
//	behaviour: yields nothing and no error for live and unrelated files
//	ft:id=karl.archive.archive.skipped
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestSkipped(t *testing.T) {
	dir := put(t, t.TempDir(), "01-window.md", live,
		"notes.md", "junk", "3-window.md", "junk")
	if got, errs := all(dir); len(got) != 0 || len(errs) != 0 {
		t.Fatalf("got %v, errors %v", got, errs)
	}
}

// TestBroken checks that a bad file is named with its line, and that its
// conversation is left out whole while others are still read.
//
//	tests: Read
//	behaviour: names a bad file's line and withholds its conversation
//	anti-test of: TestEvent
//	ft:id=karl.archive.archive.broken
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestBroken(t *testing.T) {
	one := imported("conv-a", said{"OPERATOR", "x"})
	cases := map[string]struct{ content, where string }{
		"unclosed":              {strings.Replace(one, " -->", "", 1), ":1: "},
		"unclosed, and no turn": {strings.Split(one, "\n")[0], ":1: "},
		"closed by a message": {strings.Replace(imported("conv-a",
			said{"OPERATOR", "-->"}), " -->", "", 1), ":1: "},
		"stamp":    {strings.Replace(one, "### 2020-01", "### 2020-13", 1), ":6: "},
		"preamble": {strings.Replace(one, "###", "stray\n###", 1), ":6: "},
		"titles":   {strings.Replace(one, "###", "# two\n###", 1), ":6: "},
	}
	for name, c := range cases {
		got, errs := all(put(t, t.TempDir(), "01-window.md", one,
			"02-window.md", c.content,
			"03-window.md", imported("conv-b", said{"OPERATOR", "y"})))
		if len(got) != 1 || got[0].Session.About.GetId() != "conv-b" || len(errs) != 1 ||
			!strings.Contains(errs[0].Error(), "02-window.md"+c.where) {
			t.Errorf("%s: got %v, errors %v", name, got, errs)
		}
	}
}

// lostCase checks that a file which could hold anything stops all sources.
func lostCase(t *testing.T, dir, where string) {
	t.Helper()
	put(t, dir, "01-window.md", imported("conv-a", said{"OPERATOR", "x"}))
	got, errs := all(dir)
	if len(got) != 0 || len(errs) != 1 ||
		!strings.Contains(errs[0].Error(), where) {
		t.Errorf("%s: got %v, errors %v", where, got, errs)
	}
}

// TestLost covers files that do not say which conversation they hold.
//
//	tests: Read
//	behaviour: yields no source when a file names no conversation
//	anti-test of: TestSkipped
//	ft:id=karl.archive.archive.lost
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestLost(t *testing.T) {
	one := imported("conv-b", said{"OPERATOR", "y"})
	for _, content := range []string{
		"", "# just notes\n", strings.Replace(one, " conv-b", "", 1),
		// A comment of no kind karl knows, though an id follows.
		one[strings.Index(one, " conv-b"):],
	} {
		dir := put(t, t.TempDir(), "02-window.md", content)
		lostCase(t, dir, "02-window.md:1: ")
	}
}

// TestUnreadable covers a file that cannot be opened and read. A directory
// stands in for one, since permissions do not stop every user.
//
//	tests: Read
//	behaviour: yields no source when a file cannot be read
//	anti-test of: TestLongLineAndNoFinalNewline
//	ft:id=karl.archive.archive.unreadable
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestUnreadable(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "02-window.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	lostCase(t, dir, "02-window.md")
}

// TestLongLineAndNoFinalNewline covers lines past any scanner's limit.
//
//	tests: Read
//	behaviour: reads a huge line in a file with no final newline
//	ft:id=karl.archive.archive.long_line_and_no_final_newline
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestLongLineAndNoFinalNewline(t *testing.T) {
	long := strings.Repeat("a", 3<<20)
	content := strings.TrimRight(
		imported("conv-a", said{"OPERATOR", long}), "\n")
	got := only(t, "01-window.md", content)
	if len(got) != 1 || words(t, got[0]) != long {
		t.Fatalf("got %d events", len(got))
	}
}

// TestAgain checks that items can be ranged over more than once.
//
//	tests: Source.Items
//	behaviour: gives the same items when ranged over twice
//	ft:id=karl.archive.archive.again
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestAgain(t *testing.T) {
	got, _ := all(put(t, t.TempDir(), "01-window.md",
		imported("conv-a", said{"OPERATOR", "x"})))
	first, second := turns(t, got[0]), turns(t, got[0])
	if len(first) != 1 || !slices.EqualFunc(first, second, same) {
		t.Fatalf("got %+v then %+v", first, second)
	}
}

// TestStops checks that breaking out ends the reading, of sources, errors
// and items; the runtime panics if yield is called again.
//
//	tests: Read, Source.Items
//	behaviour: yields nothing more once the caller stops
//	ft:id=karl.archive.archive.stops
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	anti-test of: TestSession
//	added: 2026-12-22
func TestStops(t *testing.T) {
	one := imported("conv-a", said{"OPERATOR", "x"})
	two := imported("conv-b", said{"OPERATOR", "y"})
	for _, first := range []string{one, "junk"} {
		dir := put(t, t.TempDir(), "01-window.md", first,
			"02-window.md", two, "03-window.md", "junk")
		for range Read(dir, "") {
			break
		}
	}
	got, _ := all(put(t, t.TempDir(), "01-window.md", one))
	for range got[0].Items {
		break
	}
	for range Read(put(t, t.TempDir(), "01-window.md", one,
		"02-window.md", two), "") {
		break
	}
}

// TestMissingDirectory wants exactly one error.
//
//	tests: Read
//	behaviour: yields exactly one error for a missing directory
//	ft:id=karl.archive.archive.missing_directory
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestMissingDirectory(t *testing.T) {
	got, errs := all(filepath.Join(t.TempDir(), "absent"))
	if len(got) != 0 || len(errs) != 1 {
		t.Fatalf("got %v, errors %v", got, errs)
	}
}

// stamp reads a directory holding one conversation and returns its stamp.
func stamp(t *testing.T, dir, called string) string {
	t.Helper()
	for s, err := range Read(dir, called) {
		if err != nil || !s.Whole || s.Stamp == "" {
			t.Fatalf("got %+v, error %v", s, err)
		}
		return s.Stamp
	}
	t.Fatal("no source")
	return ""
}

// TestStamp checks that the stamp holds still for the same files, and moves
// with their words, their names and the agent's name.
//
//	tests: Read
//	behaviour: changes the stamp with words, files and name, else not
//	ft:id=karl.archive.archive.stamp
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestStamp(t *testing.T) {
	one := imported("conv-a", said{"OPERATOR", "x"})
	dir := put(t, t.TempDir(), "01-window.md", one)
	first := stamp(t, dir, "made-up")
	if stamp(t, dir, "made-up") != first {
		t.Fatal("the same files gave another stamp")
	}
	changed := map[string]string{"agent": stamp(t, dir, "other")}
	put(t, dir, "01-window.md", one+"\n")
	changed["words"] = stamp(t, dir, "made-up")
	put(t, dir, "01-window.md", one, "02-window.md", one)
	changed["more"] = stamp(t, dir, "made-up")
	if err := os.Remove(filepath.Join(dir, "01-window.md")); err != nil {
		t.Fatal(err)
	}
	changed["file"] = stamp(t, dir, "made-up")
	for what, got := range changed {
		if got == first {
			t.Errorf("%s: stamp did not change", what)
		}
	}
}

// TestABrokenOffRangeStartsOver leaves a range early, then wants the next
// one from the start.
//
//	tests: Source.Items
//	behaviour: starts from the first item after a range is broken off
//	anti-test of: TestAgain
//	ft:id=karl.archive.archive.broken_off_range_starts_over
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestABrokenOffRangeStartsOver(t *testing.T) {
	got, _ := all(put(t, t.TempDir(), "01-window.md", imported("conv-a",
		said{"OPERATOR", "x"}, said{"assistant", "y"})))
	whole := items(t, got[0])
	for range got[0].Items {
		break
	}
	if !slices.EqualFunc(items(t, got[0]), whole, same) {
		t.Fatal("the next range did not start over")
	}
}

// TestANumberTooLarge refuses a file whose place cannot be known, rather
// than leaving it out.
//
//	tests: Read
//	behaviour: yields only an error for a file number too large to read
//	ft:id=karl.archive.archive.number_too_large
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestANumberTooLarge(t *testing.T) {
	one := imported("conv-a", said{"OPERATOR", "x"})
	lostCase(t, put(t, t.TempDir(),
		"99999999999999999999-window.md", one), "99999999999999999999")
}
