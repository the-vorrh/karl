// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"github.com/the-vorrh/vulture/generate"
	"google.golang.org/protobuf/proto"
)

// sessionID is the id of the generated transcripts.
var sessionID = generate.SessionID(seed)

// contract is docs/reading.md said again, apart from the code it checks: it
// says why each of vulture's events in turn is left out, or nothing.
type contract struct {
	codex                bool
	id                   string
	cwd, branch, version string
	named                map[vulturev1.NameKind]string
	agentLine, line      int64
	claims               string
}

// omits says why the event at an index is left out, or "" to give it.
func (of *contract) omits(all []*vulturev1.Event, at int) string {
	switch each := all[at]; {
	case each.HasUsage():
		return "usage"
	case each.GetTurn().HasCopyOf() || each.GetCall().HasCopyOf() ||
		each.GetResult().HasCopyOf():
		return "preserved copy"
	case each.HasTurn():
		return emptiness(each.GetTurn())
	case each.HasRecord():
		return of.record(each.GetRecord())
	case each.HasName():
		return of.name(each.GetName())
	case each.HasFinding():
		return unsaidYet(all, at)
	}
	return ""
}

// emptiness leaves out a turn with no words, thinking or attachment.
func emptiness(turn *vulturev1.Turn) string {
	if strings.Join(turn.GetTexts(), "") == "" &&
		len(turn.GetThinking())+len(turn.GetAttachments()) == 0 {
		return "turn with nothing in it"
	}
	return ""
}

// record leaves out one that says nothing new of where the session ran.
func (of *contract) record(record *vulturev1.Record) string {
	of.line, of.claims = record.GetCite().GetLine(), record.GetSession()
	moved := false
	for held, said := range map[*string]string{&of.cwd: record.GetCwd(),
		&of.branch:  record.GetGitBranch(),
		&of.version: record.GetVersion()} {
		if said != "" && said != *held {
			*held, moved = said, true
		}
	}
	if moved || record.HasWithdrawn() {
		return ""
	}
	return "record that did not move"
}

// name leaves out one that changes nothing that stands.
func (of *contract) name(name *vulturev1.Name) string {
	line := name.GetCite().GetLine()
	if of.codex && line == of.line && of.claims != "" &&
		of.claims != of.id {
		return "another thread's name"
	}
	if name.GetKind() == vulturev1.NameKind_NAME_KIND_AGENT {
		if line == of.agentLine {
			return "role beside a nickname"
		}
		of.agentLine = line
	}
	if said, ok := of.named[name.GetKind()]; ok && said == name.GetText() {
		return "name that stands"
	}
	of.named[name.GetKind()] = name.GetText()
	return ""
}

// unsaidYet leaves out a torn line, and a summary that may yet come.
func unsaidYet(all []*vulturev1.Event, at int) string {
	found := all[at].GetFinding()
	switch found.GetKind() {
	case vulturev1.FindingKind_FINDING_KIND_TORN:
		return "torn line"
	case vulturev1.FindingKind_FINDING_KIND_SUMMARY_MISSING:
		line := found.GetCite().GetLine()
		if slices.ContainsFunc(all[at+1:], after(line).is) {
			return ""
		}
		return "summary not yet written"
	}
	return ""
}

// after is a line some event may come later than.
type after int64

// is reports whether an event is on a later line.
func (line after) is(of *vulturev1.Event) bool {
	return citeOf(of).GetLine() > int64(line)
}

// same reports whether an item's event is vulture's, but for the media the
// contract replaces.
func same(given, made *vulturev1.Event) bool {
	if proto.Equal(given, made) {
		return true
	}
	if !holdsPicture(made) || holdsPicture(given) {
		return false
	}
	bare, _ := proto.Clone(made).(*vulturev1.Event)
	bare.GetResult().SetContent(given.GetResult().GetContent())
	return proto.Equal(given, bare)
}

// pictureData is the base64 of every attachment the generators write.
const pictureData = "bWFkZS11cCBhdHRhY2htZW50"

// holdsPicture reports whether a result's content has the picture in it.
func holdsPicture(of *vulturev1.Event) bool {
	return strings.Contains(of.GetResult().GetContent(), pictureData)
}

// tally counts what became of one session's events.
type tally struct {
	given int
	left  map[string]int
}

// take removes the item holding an event, if one does.
func take(items []stream.Item,
	event *vulturev1.Event) ([]stream.Item, bool) {
	at := slices.IndexFunc(items, func(each stream.Item) bool {
		return same(each.Event, event)
	})
	if at < 0 {
		return items, false
	}
	return slices.Delete(items, at, at+1), true
}

// counted matches every event of a session with an item or a reason, and
// returns the items no event accounts for.
func counted(t *testing.T, name string, from heard) (tally,
	[]stream.Item) {
	t.Helper()
	all, items := from.events, from.items()
	rules := contract{id: from.id,
		codex: strings.Contains(name, "codex"),
		named: map[vulturev1.NameKind]string{}}
	made := tally{left: map[string]int{}}
	for at, each := range all {
		why := rules.omits(all, at)
		rest, found := take(items, each)
		if found != (why == "") {
			t.Errorf("%s: event %d, given %v, omitted as %q: %v", name,
				at, found, why, each)
		}
		items = rest
		if found {
			made.given++
		} else {
			made.left[why]++
		}
	}
	return made, items
}

// TestNothingGoesMissing counts both sides for every harness.
//
//	tests: Source
//	behaviour: gives or accounts for every event vulture yields
//	ft:id=karl.sessions.count.nothing_goes_missing
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic;logs-telemetry
//	ft:objective=none
//	ft:no-antitest=census
//	added: 2026-12-22
func TestNothingGoesMissing(t *testing.T) {
	t.Parallel()
	every := everyRead(t)
	reasons := map[string]int{}
	given, total := 0, 0
	for _, name := range slices.Sorted(maps.Keys(every)) {
		got, spare := counted(t, name, every[name])
		for _, each := range spare {
			turn := each.Event.GetTurn()
			if turn == nil || turn.HasRole() || turn.HasKind() {
				t.Errorf("%s: an item from nowhere: %v", name, each.Event)
			}
		}
		given += got.given
		total += got.given
		for why, count := range got.left {
			reasons[why] += count
			total += count
		}
	}
	report, _ := json.Marshal(reasons)
	t.Logf("%d of %d given, left out: %s", given, total, report)
}

// TestEveryCiteNamesItsSession checks each item's cite.
//
//	tests: Source
//	behaviour: cites each item's session, at positions from one
//	ft:id=karl.sessions.count.every_cite_names_its_session
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=census
//	added: 2026-12-22
func TestEveryCiteNamesItsSession(t *testing.T) {
	t.Parallel()
	for name, from := range everyRead(t) {
		about := from.source.Session.About
		for index, each := range from.read {

			cited := citeOf(each.Event)
			if cited.GetSession() != about.GetId() || cited.GetLine() == 0 {
				t.Errorf("%s: item %d cites %v", name, index, cited)
			}
			if each.Position != int64(index+1) || each.Medium != "" {
				t.Errorf("%s: item %d is at %d", name, index,
					each.Position)
			}
		}
	}
}
