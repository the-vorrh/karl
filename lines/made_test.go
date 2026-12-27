// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package lines_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/lines"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// base is a made up time.
var base = time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)

// stamped is a moment so many minutes on.
func stamped(minute int) *timestamppb.Timestamp {
	return timestamppb.New(base.Add(time.Duration(minute) * time.Minute))
}

// cite cites a message on a line.
func cite(record string, line int) *vulturev1.Cite {
	b := vulturev1.Cite_builder{Record: &record}
	n := int64(line)
	b.Line = &n
	return b.Build()
}

// noted is the record of a message, said at a minute, or at none.
func noted(record string, line, minute int) *vulturev1.Event {
	r := vulturev1.Record_builder{Cite: cite(record, line), Uuid: &record}
	if minute > 0 {
		r.Time = stamped(minute)
	}
	return vulturev1.Event_builder{Record: r.Build()}.Build()
}

// turn is what a message says, of a kind, with no time of its own.
func turn(
	record string, line int, kind vulturev1.TurnKind, text string,
) *vulturev1.Event {
	b := vulturev1.Turn_builder{Cite: cite(record, line), Kind: &kind,
		Role: vulturev1.Role_ROLE_USER.Enum(), Texts: []string{text}}
	return vulturev1.Event_builder{Turn: b.Build()}.Build()
}

// said is a typed turn.
func said(record string, line int, text string) *vulturev1.Event {
	return turn(record, line, vulturev1.TurnKind_TURN_KIND_TYPED, text)
}

// session is a made conversation of an id.
func session(id string) *vulturev1.Session {
	title := "made " + id
	return vulturev1.Session_builder{Id: &id, Title: &title}.Build()
}

// text is a message as one line, with what karl is to pass over beside it.
func text(t testing.TB, name string, of proto.Message) string {
	t.Helper()
	value, err := protojson.Marshal(of)
	if err != nil {
		t.Fatal(err)
	}
	// The writer's own field may hold what is no text.
	return `{"` + name + `":` + string(value) +
		`,"other":{"from":"` + "\xff" + `","a":1,"a":2}}` + "\n"
}

// conversation is a file's words: a session and its events.
func conversation(
	t testing.TB, id string, events ...*vulturev1.Event,
) string {
	t.Helper()
	all := []string{text(t, "session", session(id))}
	for _, of := range events {
		all = append(all, text(t, "event", of))
	}
	return strings.Join(all, "")
}

// put writes files, given as name and content pairs, into a new folder.
func put(t testing.TB, pairs ...string) lines.Dir {
	t.Helper()
	dir := t.TempDir()
	for i := 0; i < len(pairs); i += 2 {
		path := filepath.Join(dir, pairs[i])
		if err := os.WriteFile(path, []byte(pairs[i+1]), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return lines.Dir{Platform: "chatgpt", Path: dir}
}

// all drains folders into their sources and errors.
func all(dirs ...lines.Dir) (sources []stream.Source, errs []error) {
	for s, err := range lines.ReadAll(dirs...) {
		if err != nil {
			errs = append(errs, err)
			continue
		}
		sources = append(sources, s)
	}
	return sources, errs
}

// drain gives a source's items, and the error that ended them.
func drain(s stream.Source) (got []stream.Item, failed error) {
	for item, err := range s.Items {
		if err != nil {
			return got, err
		}
		got = append(got, item)
	}
	return got, nil
}

// only is the one source of a conversation's file, and its items.
func only(
	t testing.TB, events ...*vulturev1.Event,
) (stream.Source, []stream.Item) {
	t.Helper()
	sources, errs := all(put(t, "a.jsonl", conversation(t, "c", events...)))
	if len(sources) != 1 || len(errs) != 0 {
		t.Fatal(len(sources), errs)
	}
	got, err := drain(sources[0])
	if err != nil {
		t.Fatal(err)
	}
	return sources[0], got
}
