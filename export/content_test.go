// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package export_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/export"
	"github.com/the-vorrh/karl/store"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// TestResultsAsTheyWere writes results of each shape of content.
//
//	tests: Write
//	behaviour: keeps a result's words, whatever shape its content takes
//	ft:id=karl.export.write.results
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestResultsAsTheyWere(t *testing.T) {
	t.Parallel()
	failed := gave("c", `[{"type":"text","text":"bang"},`+
		`{"type":"text","text":"again"}]`)
	failed.GetResult().SetError(true)
	s := holding(t, event(1, calls("c", "T", "{}")),
		event(2, gave("c", `[{"type":"image","media_type":"image/png"}]`)),
		event(3, gave("c", `{"odd":1}`)), event(4, gave("c", "")),
		event(5, failed), event(6, gave("c", "plain words")))
	got, counts := written(t, s)
	want := []string{
		`toolT {"content_type":"text","parts":["{\"type\":\"image\",` +
			`\"media_type\":\"image/png\"}"]}`,
		`toolT {"content_type":"text","parts":["{\"odd\":1}"]}`,
		`toolT {"content_type":"text","parts":[]}`,
		`toolT {"content_type":"system_error","text":"bang\n\nagain",` +
			`"name":"error"}`,
		`toolT {"content_type":"text","parts":["plain words"]}`}
	if have := said(t, got)[1:]; !slices.Equal(have, want) ||
		counts.Changed["result blocks that are not words, "+
			"written as JSON"] != 2 {
		t.Errorf("got %q, %+v", have, counts)
	}
}

// TestFilesByTypeNameAndSize writes a turn with a file and no words.
//
//	tests: Write
//	behaviour: names each attachment by type, name and size
//	ft:id=karl.export.write.files
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestFilesByTypeNameAndSize(t *testing.T) {
	t.Parallel()
	look := turnBy(vulturev1.Role_ROLE_USER,
		vulturev1.TurnKind_TURN_KIND_TYPED)
	a := &vulturev1.Attachment{}
	a.SetMimeType("image/png")
	a.SetBytes(7)
	b := &vulturev1.Attachment{}
	b.SetName("notes.pdf")
	look.GetTurn().SetAttachments([]*vulturev1.Attachment{a, b})
	got, _ := written(t, holding(t, event(1, look)))
	meta := string(got.line(t)[0].Metadata)
	for _, want := range []string{`"mimeType":"image/png","size":7`,
		`"name":"notes.pdf"`} {
		if !strings.Contains(meta, want) {
			t.Errorf("lacks %s: %s", want, meta)
		}
	}
}

// TestANoticeIsNotShownAsThePersons writes messages delivered mid-task,
// which have no role: a person's, and one the harness and an agent sent.
//
//	tests: Write
//	behaviour: hides what opens as a notice, and shows a person's words
//	ft:id=karl.export.write.notice
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestANoticeIsNotShownAsThePersons(t *testing.T) {
	t.Parallel()
	sent := func(text string) *vulturev1.Event {
		return turnBy(vulturev1.Role_ROLE_UNSPECIFIED,
			vulturev1.TurnKind_TURN_KIND_UNSPECIFIED, text)
	}
	got, _ := written(t, holding(t, event(1, sent("and by weight")),
		event(2, sent("<task-notification>done</task-notification>")),
		event(3, sent("<agent-message from=\"b\">balanced"))))
	for i, hides := range []bool{false, true, true} {
		meta := string(got.line(t)[i].Metadata)
		if strings.Contains(meta, "hidden") != hides {
			t.Errorf("message %d hidden is not %v: %s", i, hides, meta)
		}
	}
}

// TestWhatIsMissingOrTwiceIsStillWritten writes events with no time, no
// session, short names, no tool and no call, and one event given twice.
//
//	tests: Write
//	behaviour: writes what is there of an event, and one node for one name
//	ft:id=karl.export.write.sparse
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestASessionBecomesAConversation
//	added: 2026-12-23
func TestWhatIsMissingOrTwiceIsStillWritten(t *testing.T) {
	t.Parallel()
	bare := []store.Stored{
		{Ref: "r1", Event: calls("", "", "{}")},
		{Ref: "r2", Event: gave("", `""`)},
		{Ref: "r3", Event: gave("", "null")},
		{Ref: "r4", Event: gave("", `"cut`)},
		{Ref: "r5", Event: typed("once")},
		{Ref: "r5", Event: typed("twice")},
	}
	got, counts := written(t, holding(t, bare...))
	if got.ID != "claude:a" || string(got.Created) != "null" ||
		counts.Messages != 6 {
		t.Fatalf("%q %s %+v", got.ID, got.Created, counts)
	}
	text := got.Mapping[export.MessageID("r5")]
	if len(got.Mapping) != 6 || !strings.Contains(
		string(text.Message.Content), "twice") {
		t.Errorf("%d nodes, %s", len(got.Mapping), text.Message.Content)
	}
	for ref, want := range map[string]string{
		"r1": `"text":"{}"`, "r2": `"parts":[""]`,
		"r3": `"parts":[""]`, "r4": `"parts":["\"cut"]`,
	} {
		m := got.Mapping[export.MessageID(ref)].Message
		if !strings.Contains(string(m.Content), want) ||
			string(m.Created) != "null" ||
			ref == "r1" && m.Recipient != "tool" {
			t.Errorf("%s is %s to %s", ref, m.Content, m.Recipient)
		}
	}
}
