// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"github.com/the-vorrh/vulture/generate"
	"google.golang.org/protobuf/proto"
)

// long is the generator's words, made far longer than it asks for.
type long struct{ generate.Words }

// longest is the least long writes, far past where a reader might cut.
const longest = 40 << 10

// Text writes at least longest bytes, whatever length was asked.
func (of long) Text(length int) string {
	return of.Words.Text(max(length, longest))
}

// TestALongResultIsGivenWhole reads results far too long to show.
//
//	tests: Source
//	behaviour: gives a very long result without cutting it
//	anti-test of: TestMediaIsReplaced
//	ft:id=karl.sessions.given.a_long_result_is_given_whole
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestALongResultIsGivenWhole(t *testing.T) {
	t.Parallel()
	for _, form := range forms {
		form.name = "tools"
		body := form.render(t, sessionID,
			long{generate.Plain(seed)})
		from := form.open(t, sessionID, body)
		items, whole := from.items(t), 0
		for _, made := range from.events(t) {
			size := len(made.GetResult().GetContent())
			if size < longest || holdsPicture(made) {
				continue
			}
			whole++
			if _, found := take(items, made); !found {
				t.Errorf("%+v: a result of %d bytes changed", form, size)
			}
		}
		if whole == 0 {
			t.Fatalf("%+v: no long result", form)
		}
	}
}

// replaced is what stands where the generator's picture was.
const replaced = "[attached image/png, 18 bytes]"

// TestMediaIsReplaced looks for the generator's picture among the results,
// and for what stands in its place.
//
//	tests: Source
//	behaviour: replaces base64 media in results with a description
//	ft:id=karl.sessions.given.media_is_replaced
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestMediaIsReplaced(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for name, from := range everyRead(t) {
		for _, each := range from.read {
			content := each.Event.GetResult().GetContent()

			if holdsPicture(each.Event) {
				t.Errorf("%s: kept a picture", name)
			}
			if strings.Contains(content, replaced) {
				seen[name] = true
			}
		}
	}
	// crush and agy keep a picture outside the result's content.
	for _, name := range []string{"claude tools", "opencode", "gemini"} {
		if !seen[name] {
			t.Errorf("%s: nothing stands where the picture was", name)
		}
	}
}

// pictured returns the first result of a session with a picture in it.
func pictured(t *testing.T) *vulturev1.Event {
	t.Helper()
	body := transcript{name: "tools"}.render(t, "", generate.Plain(seed))
	for _, each := range claudeSession(t, body).events(t) {
		if holdsPicture(each) {
			return each
		}
	}
	t.Fatal("no result with a picture")
	return nil
}

// TestMediaIsReplacedOnACopy leaves vulture's event as it was, and passes
// on an event that needs no change.
//
//	tests: withoutMedia
//	behaviour: changes a copy only, and only when there is media
//	ft:id=karl.sessions.given.media_is_replaced_on_a_copy
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestOnlyBase64IsTaken
//	added: 2026-12-22
func TestMediaIsReplacedOnACopy(t *testing.T) {
	t.Parallel()
	made := pictured(t)
	before := proto.Clone(made)
	given := withoutMedia(made)
	if !proto.Equal(made, before) || given == made {
		t.Error("vulture's own event was changed")
	}
	if holdsPicture(given) || !holdsPicture(made) {
		t.Error("the copy still holds the picture")
	}
	plain := resultSaying(`"plain words"`)
	if withoutMedia(plain) != plain {
		t.Error("an event with no media was copied")
	}
}

// resultSaying is a result with this content.
func resultSaying(content string) *vulturev1.Event {
	result := new(vulturev1.Result)
	result.SetContent(content)
	event := new(vulturev1.Event)
	event.SetResult(result)
	return event
}

// changes maps a result's content to what it becomes. The data is nine
// bytes once decoded.
var changes = map[string]string{
	`"plain words"`: `"plain words"`,
	`"data:image/png;base64,bWFkZS11cCBp"`: `"[attached ` +
		`image/png, 9 bytes]"`,
	`[{"image_url": "data:image/gif;base64,bWFkZS11cCBp"}]`: `[{` +
		`"image_url": "[attached image/gif, 9 bytes]"}]`,
	`[{"mimeType":"text/plain","data":"made up words"}]`: `[{` +
		`"mimeType":"text/plain","data":"made up words"}]`,
	`{"type":"base64","media_type":"x/y","data":"bWFkZS11cCBp"}`: `{` +
		`"type":"base64","media_type":"x/y",` +
		`"data":"[attached x/y, 9 bytes]"}`,
	"": "",
	// Words that only look like a data url are left alone.
	`"data:not a type;base64,bWFkZS11cCBp"`: `"data:not a type;` +
		`base64,bWFkZS11cCBp"`,
}

// TestOnlyBase64IsTaken changes media and nothing else.
//
//	tests: withoutMedia
//	behaviour: takes base64 out and leaves all other content
//	ft:id=karl.sessions.given.only_base64_is_taken
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestOnlyBase64IsTaken(t *testing.T) {
	t.Parallel()
	for given, want := range changes {
		if got := withoutMedia(resultSaying(given)).GetResult().GetContent(); got != want {
			t.Errorf("%q: got %q", given, got)
		}
	}
}

// settled makes every record of a generated transcript name one directory,
// branch and version.
func settled(body []byte) []byte {
	for field, value := range map[string]string{
		"cwd": "/made-up/one", "gitBranch": "made-up", "version": "1.0",
	} {
		found := regexp.MustCompile(`"` + field + `":"[^"]*"`)
		body = found.ReplaceAll(body,
			[]byte(`"`+field+`":"`+value+`"`))
	}
	return body
}

// movedAt changes one field on a line and every line after it.
func movedAt(body []byte, line int, was, is string) []byte {
	all := bytes.SplitAfter(body, []byte("\n"))
	for i := line - 1; i < len(all); i++ {
		all[i] = bytes.ReplaceAll(all[i], []byte(was), []byte(is))
	}
	return bytes.Join(all, nil)
}

// records returns the lines of the records given.
func records(items []stream.Item) []int64 {
	var made []int64
	for _, each := range items {
		if each.Event.HasRecord() {
			made = append(made, each.Event.GetRecord().GetCite().GetLine())
		}
	}
	return made
}

// moves are changes of directory, branch and version, each from a line on,
// and the records that should be given once they are made.
var moves = []struct {
	line    int
	was, is string
	want    []int64
}{
	{1, "x", "x", []int64{1}},
	{3, "/made-up/one", "/made-up/two", []int64{1, 3}},
	{5, `"gitBranch":"made-up"`, `"gitBranch":"other"`, []int64{1, 3, 5}},
	{7, `"version":"1.0"`, `"version":"2.0"`, []int64{1, 3, 5, 7}},
}

// TestARecordIsGivenWhenTheSessionMoves changes where a session runs part
// way through, and finds a record for each change and none for a repeat.
//
//	tests: Source
//	behaviour: gives a record for each move and none for a repeat
//	ft:id=karl.sessions.given.a_record_is_given_when_the_session_moves
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestARecordIsGivenWhenTheSessionMoves(t *testing.T) {
	t.Parallel()
	body := settled(transcript{name: "tools"}.render(t, "",
		generate.Plain(seed)))
	for _, move := range moves {
		body = movedAt(body, move.line, move.was, move.is)
		got := records(claudeSession(t, body).items(t))
		if !slicesEqual(got, move.want) {
			t.Errorf("records at %v, want %v", got, move.want)
		}
	}
}
