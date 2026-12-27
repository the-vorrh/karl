// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/the-vorrh/karl/archive"
	"github.com/the-vorrh/karl/lines"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// eventsDir makes a folder with one conversation of one turn, as lines.
func eventsDir(t *testing.T, id, words string) lines.Dir {
	t.Helper()
	record := "m1"
	cite := vulturev1.Cite_builder{Record: &record}.Build()
	turn := vulturev1.Turn_builder{Cite: cite, Texts: []string{words},
		Role: vulturev1.Role_ROLE_USER.Enum()}
	var text []byte
	for name, of := range map[string]proto.Message{
		"session": vulturev1.Session_builder{Id: &id}.Build(),
		"event":   vulturev1.Event_builder{Turn: turn.Build()}.Build(),
	} {
		value, err := protojson.Marshal(of)
		if err != nil {
			t.Fatal(err)
		}
		line := []byte(`{"` + name + `":` + string(value) + "}\n")
		// The session is the first line.
		if name == "session" {
			text = append(line, text...)
		} else {
			text = append(text, line...)
		}
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, id+".jsonl"), text)
	return lines.Dir{Platform: "chatgpt", Path: dir}
}

// counting answers with how many matches there are of each word.
func counting(t *testing.T, config *serve.Config, words ...string) {
	t.Helper()
	_, answerer := configured(t, config.Dir)
	answerer.EXPECT().Answer(gomock.Any(), gomock.Any(), gomock.Any(),
		gomock.Any()).AnyTimes().DoAndReturn(func(ctx context.Context,
		karl serve.Karl, _ []byte, _ serve.Currency) (
		serve.Given, error) {
		var got []int
		var failed error
		for _, word := range words {
			found, err := karl.Find(ctx, word, stream.Span{}, 5)
			got, failed = append(got, found.Total), errors.Join(failed, err)
		}
		return text(fmt.Sprint(got)), failed
	})
	config.Answerer = answerer
}

// TestEventsTakeTheArchivesPlace runs karl on an archive, then on a folder
// of events holding the same conversation in place of it.
//
//	tests: Server, lines.ReadAll, collect.Run
//	behaviour: replaces a conversation from the archive with its events
//	ft:id=karl.serve.events.in_place
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=both-cases-here
//	added: 2026-12-23
func TestEventsTakeTheArchivesPlace(t *testing.T) {
	t.Parallel()
	config := real(t)
	config.Homes = nil
	counting(t, &config, "quokka", "numbat")
	var got []string
	for _, from := range []struct {
		archives []archive.Dir
		events   []lines.Dir
	}{
		{archives: config.Archives},
		{events: []lines.Dir{eventsDir(t, "conv-a", "a numbat answer")}},
	} {
		config.Archives, config.Events = from.archives, from.events
		s, err := serve.New(config)
		if err != nil {
			t.Fatal(err)
		}
		status, answer := finished(t, s, config.Dir)
		if status.Failed != 0 {
			t.Fatalf("%+v", status.Failures)
		}
		// A source replaced whole is accounted for, and adds up.
		if status.Sentinels.Tripped() {
			t.Errorf("sentinels: %+v", status.Sentinels)
		}
		got = append(got, answer)
	}
	if got[0] != "[1 0]" || got[1] != "[0 1]" {
		t.Errorf("found %q", got)
	}
}

// TestEventsListing reads the folders again only when a file changes.
//
//	tests: eventsLister.List
//	behaviour: reads the folders again only when a file changes
//	ft:id=karl.serve.events.listing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=both-cases-here
//	added: 2026-12-23
func TestEventsListing(t *testing.T) {
	t.Parallel()
	dir := eventsDir(t, "c", "words")
	lister := serve.NewEventsLister([]lines.Dir{dir})
	if got := lister.List(t.Context(), true); len(got.Sources) != 1 {
		t.Fatalf("got %+v", got)
	}
	if !lister.List(t.Context(), false).Same ||
		lister.List(t.Context(), true).Same {
		t.Fatal("wrong about what is the same")
	}
	write(t, filepath.Join(dir.Path, "bad.jsonl"), []byte("junk\n"))
	got := lister.List(t.Context(), false)
	if got.Same || len(got.Failures) != 1 || len(got.Sources) != 1 ||
		got.Failures[0].Origin != "events" {
		t.Fatalf("got %+v", got)
	}
}

// TestWhatUpdateBringsCanBeFound adds a conversation to a folder a real karl
// has read, asks for a look, and then searches.
//
//	tests: Server.Update, Recall.Find
//	behaviour: what a look brought can be found once it has said so
//	ft:id=karl.serve.events.update_found
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-by=TestUpdateWithNothingNew
//	added: 2026-12-23
func TestWhatUpdateBringsCanBeFound(t *testing.T) {
	t.Parallel()
	config := real(t)
	dir := eventsDir(t, "first", "a quokka question")
	config.Homes, config.Archives = nil, nil
	config.Events = []lines.Dir{dir}
	config.Timing.Every = time.Hour
	counting(t, &config, "numbat")
	s, err := serve.New(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Stop(context.Background()) }()
	client := serve.NewClient(config.Dir)
	// The first look waits out the first pass.
	if _, err := client.Update(t.Context()); err != nil {
		t.Fatal(err)
	}
	second := eventsDir(t, "second", "a numbat answer")
	name := "second.jsonl"
	err = os.Rename(filepath.Join(second.Path, name),
		filepath.Join(dir.Path, name))
	if err != nil {
		t.Fatal(err)
	}
	came, err := client.Update(t.Context())
	reply, other := client.Ask(t.Context(), []byte(`{}`))
	if err != nil || other != nil || came.Sessions != 1 ||
		came.Events != 1 || reply.Answer != "[1]" {
		t.Errorf("came %+v, found %q, %v %v", came, reply.Answer, err, other)
	}
}
