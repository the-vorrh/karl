// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"github.com/the-vorrh/vulture/generate"
	"github.com/the-vorrh/vulture/generate/database"
)

// planted are the made histories that hold what a sentinel is for: a line
// of a type no harness writes.
var planted = []string{"damaged", "everything"}

// TestEveryHarnessHistoryIsAccountedFor reads the generated history of each
// harness and finds every line, row and message accounted for.
//
//	tests: Source
//	behaviour: accounts for every unit of every harness's generated history
//	ft:id=karl.sessions.account.every_history_is_accounted_for
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestEveryHarnessHistoryIsAccountedFor(t *testing.T) {
	t.Parallel()
	for name, of := range everySession(t) {
		source := of.source()
		for _, err := range source.Items {
			if err != nil {
				t.Fatal(name, err)
			}
		}
		account := source.Account()
		unknown := account.Of[stream.UnitUnknown] > 0
		plants := slices.ContainsFunc(planted, func(each string) bool {
			return strings.HasSuffix(name, each)
		})
		if faults := account.Faults(); len(faults) > 0 ||
			account.Units == 0 || unknown != plants {
			t.Errorf("%s: %v, %+v", name, faults, account)
		}
	}
}

// TestALineNothingIsSaidOfIsNotAccountedFor drops what vulture says of one
// line, which must then be a fault.
//
//	tests: Source
//	behaviour: faults a line counted that nothing was said of
//	anti-test of: TestEveryHarnessHistoryIsAccountedFor
//	ft:id=karl.sessions.account.a_line_nothing_is_said_of
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestALineNothingIsSaidOfIsNotAccountedFor(t *testing.T) {
	t.Parallel()
	books := &accountant{isLines: true}
	said := func(line int64) {
		cite := vulturev1.Cite_builder{Line: &line}.Build()
		books.saw(vulturev1.Event_builder{Record: vulturev1.Record_builder{
			Cite: cite}.Build()}.Build(), nil)
	}
	for range 3 {
		books.passed([]byte("{}\n"))
	}
	said(1)
	said(3)
	got := books.close()
	if got.Units != 3 || got.Of[stream.UnitUnaccounted] != 1 ||
		len(got.Faults()) != 1 {
		t.Errorf("%+v: %v", got, got.Faults())
	}
}

// TestAPackedRolloutIsCountedAsAPlainOne unpacks a compressed rollout to
// count its lines, and accounts for them as for the plain file.
//
//	tests: Source
//	behaviour: accounts for a compressed rollout's lines as a plain one's
//	ft:id=karl.sessions.account.a_packed_rollout
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestALineNothingIsSaidOfIsNotAccountedFor
//	added: 2026-12-23
func TestAPackedRolloutIsCountedAsAPlainOne(t *testing.T) {
	t.Parallel()
	var got [2]stream.Account
	for i, form := range []generate.Form{{}, {Compressed: true}} {
		body, err := generate.Rollout("tools", sessionID,
			generate.Plain(seed), form)
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		path := transcript{codex: true}.place(root, sessionID)
		if form.Compressed {
			path += packed
		}
		write(t, path, body)
		library, err := vulture.OpenCodex(root)
		if err != nil {
			t.Fatal(err)
		}
		source := find(t, library, sessionID).source()
		for _, err := range source.Items {
			if err != nil {
				t.Fatal(err)
			}
		}
		got[i] = source.Account()
	}
	if got[0].Units == 0 || unlike(got[0], got[1]) != "" ||
		len(got[1].Faults()) != 0 {
		t.Errorf("plain %+v, packed %+v", got[0], got[1])
	}
}

// TestADatabaseIsCountedHoweverItWasLeft counts rows of a database closed
// clean, left with its log, and kept with no log at all.
//
//	tests: unitsIn, readingMode
//	behaviour: counts a database's rows in each state it may be left in
//	ft:id=karl.sessions.account.a_database_is_counted
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestADatabaseIsCountedHoweverItWasLeft(t *testing.T) {
	t.Parallel()
	for name, odd := range map[string]database.Odd{
		"clean": {Seed: 1}, "left with its log": {Seed: 1, LeftLog: true},
	} {
		made, err := database.Crush(t.TempDir(), database.Scenario{
			Steps: []database.Step{{Typed: true}, {Typed: true}}}, odd)
		if err != nil {
			t.Fatal(err)
		}
		n, err := unitsIn(t.Context(), made.Path, "crush", made.Session)
		if err != nil || n != 2 {
			t.Errorf("%s: %d rows, %v", name, n, err)
		}
	}
}

// TestADatabaseThatCannotBeCountedIsAFault gives no count for one that
// cannot be asked, so that what was read does not add up to it.
//
//	tests: unitsIn
//	behaviour: fails to count what is no database, or is not there
//	anti-test of: TestADatabaseIsCountedHoweverItWasLeft
//	ft:id=karl.sessions.account.a_database_that_cannot_be_counted
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestADatabaseThatCannotBeCountedIsAFault(t *testing.T) {
	t.Parallel()
	noise := filepath.Join(t.TempDir(), "made-up.db")
	write(t, noise, []byte("made up, and no database at all"))
	for _, path := range []string{noise, noise + "-gone"} {
		n, err := unitsIn(t.Context(), path, "crush", "made-up")
		if err == nil || n != 0 {
			t.Errorf("%s: %d rows, %v", filepath.Base(path), n, err)
		}
	}
	account := stream.Account{Of: map[string]int64{stream.UnitKept: 2}}
	if len(account.Faults()) == 0 {
		t.Error("two read of none counted is not a fault")
	}
}

// TestGeminiMessagesAreCountedByID counts each message once, wherever a
// file of either form holds one.
//
//	tests: geminiIDs
//	behaviour: counts a Gemini file's message ids once, wherever listed
//	ft:id=karl.sessions.account.gemini_messages_by_id
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestEveryHarnessHistoryIsAccountedFor
//	added: 2026-12-23
func TestGeminiMessagesAreCountedByID(t *testing.T) {
	t.Parallel()
	log := `{"sessionId":"s","projectHash":"p","messages":[{"id":"h"}]}
{"id":"a","type":"user"}
{"$set":{}}
{"$set":{"messages":[{"id":"a"},{"id":"set"},"word",{"id":7}]}}
{"$patch":{"id":"x"},"id":"x"}
{"$rewindTo":"a","id":"y"}
{"id":"a","type":"user"}
{"id":"b"}`
	document := "{\n" + `"sessionId":"s","messages":[{"id":"a"},` +
		`{"id":"b"},"word",{"id":""}]}`
	for body, want := range map[string]int64{log: 4, document: 2} {
		path := filepath.Join(t.TempDir(), "made-up.json")
		write(t, path, []byte(body))
		if n, err := geminiIDs(path); err != nil || n != want {
			t.Errorf("%d messages, %v", n, err)
		}
	}
	if _, err := geminiIDs(filepath.Join(t.TempDir(), "gone")); err == nil {
		t.Error("counted a file that is not there")
	}
}

// unnamed are rows of a Gemini file that lack an id or a type, each of
// which is a unit of its own.
var unnamed = []string{
	`{"content":"made"}`, `{"id":"","type":"user"}`, `{"id":"untyped"}`,
	`"word"`, `{"id":7,"type":"user"}`,
}

// geminiAccount reads a made Gemini session whose file is changed, and
// gives its account.
func geminiAccount(t *testing.T,
	change func(path, id string) string) stream.Account {
	t.Helper()
	home, id := inGemini(t, database.Scenario{Steps: steps})
	library, err := vulture.OpenHomes(home)
	if err != nil {
		t.Fatal(err)
	}
	id = change(find(t, library, id).session.GetPath(), id)
	source := find(t, library, id).source()
	for _, err := range source.Items {
		if err != nil {
			t.Fatal(err)
		}
	}
	return source.Account()
}

// TestGeminiRowsAddUpWhateverTheyLack appends rows with no id or no type
// to a log, and writes them in a document. Each is a unit, two of them
// malformed, and none a fault.
//
//	tests: Source
//	behaviour: counts a Gemini row with no id or type, and raises no fault
//	ft:id=karl.sessions.account.gemini_rows_with_no_id
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestALineNothingIsSaidOfIsNotAccountedFor
//	added: 2026-12-23
func TestGeminiRowsAddUpWhateverTheyLack(t *testing.T) {
	t.Parallel()
	more := append([]string{"not json"}, unnamed...)
	whole := geminiAccount(t, func(_, id string) string { return id })
	log := geminiAccount(t, func(path, id string) string {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		body = append(body, strings.Join(more, "\n")+"\n"...)
		write(t, path, body)
		return id
	})
	document := geminiAccount(t, func(path, _ string) string {
		write(t, path, []byte("{\n"+`"sessionId":"s","messages":[`+"\n"+
			strings.Join(unnamed, ",\n")+"\n]}"))
		return strings.TrimSuffix(filepath.Base(path), ".jsonl")
	})
	if len(log.Faults()) > 0 || log.Units != whole.Units+int64(len(more)) ||
		log.Of[stream.UnitMalformed] != 2 {
		t.Errorf("a log of %d: %v, %+v", whole.Units, log.Faults(), log)
	}
	if len(document.Faults()) > 0 ||
		document.Units != int64(len(unnamed)) {
		t.Errorf("a document: %v, %+v", document.Faults(), document)
	}
}
