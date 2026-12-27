// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

// Package trial_test puts a made stream through karl, from collecting to
// answering, and scores what comes back against the answer key.
package trial_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"

	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// TestMain runs the tests beside a Postgres of their own, and clears away
// the world they share.
//
//	tests: pgtest.Start
//	behaviour: the package's tests run beside a throwaway Postgres
//	ft:id=karl.trial.main
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestMain(m *testing.M) {
	stop := pgtest.Start()
	dir, err := os.MkdirTemp("", "trial")
	if err != nil {
		panic(err)
	}
	kept.dir = dir
	code := m.Run()
	if kept.world != nil {
		kept.world.store.Close()
	}
	_ = os.RemoveAll(dir)
	stop()
	os.Exit(code)
}

// kept is the world that the tests which only read one share.
var kept struct {
	sync.Mutex
	world *world
	// dir holds its index.
	dir string
	// answers are what it says to every question, once asked.
	answers []recall.Answer
}

// every is more moments than any question here makes.
const every = 1 << 20

// plan is what the scored stream is made to: four of each sort of fact.
var plan = generate.Plan{Seed: 1, Sessions: 48, Events: 4800}

// world is a made stream, a store it was collected into, and an index.
type world struct {
	made    *generate.Made
	url     string
	store   *store.Store
	index   string
	recall  *recall.Recall
	sources []stream.Source
}

// sourcesOf is what a plan's stream gives.
func sourcesOf(t testing.TB, m *generate.Made) []stream.Source {
	t.Helper()
	var all []stream.Source
	for source, err := range m.Sources() {
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, source)
	}
	return all
}

// each yields the sources.
func each(all []stream.Source) iter.Seq2[stream.Source, error] {
	return func(yield func(stream.Source, error) bool) {
		for _, source := range all {
			if !yield(source, nil) {
				return
			}
		}
	}
}

// built is an empty store, and an index of it in a directory, with a made
// stream to put in them.
func built(t testing.TB, p generate.Plan, dir string) *world {
	t.Helper()
	m := generate.New(p)
	w := &world{made: m, url: pgtest.Fresh(t), sources: sourcesOf(t, m),
		index: filepath.Join(dir, "index")}
	s, err := store.Open(context.Background(), w.url)
	if err != nil {
		t.Fatal(err)
	}
	w.store, w.recall = s, indexAt(t, s, w.index)
	return w
}

// opened is a world of the test's own, which it may write to.
func opened(t testing.TB, p generate.Plan) *world {
	t.Helper()
	w := built(t, p, t.TempDir())
	t.Cleanup(w.store.Close)
	return w
}

// indexAt opens the index saved at a path.
func indexAt(t testing.TB, s *store.Store, path string) *recall.Recall {
	t.Helper()
	r, err := recall.Open(context.Background(), s, path)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// gather collects sources, all of which must be stored.
func (w *world) gather(t testing.TB, all []stream.Source) collect.Report {
	t.Helper()
	got, err := collect.Run(context.Background(), w.store, each(all))
	if err != nil || got.Failed != 0 {
		t.Fatal(got, err)
	}
	return got
}

// follow brings the index up to the store.
func (w *world) follow(t testing.TB) {
	t.Helper()
	if err := w.recall.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// small is the least plan that has one of everything.
var small = generate.Plan{Seed: 1, Sessions: 11, Events: 264}

// filled is a world of the test's own with its stream collected and
// followed.
func filled(t testing.TB, p generate.Plan) *world {
	t.Helper()
	w := opened(t, p)
	w.gather(t, w.sources)
	w.follow(t)
	return w
}

// shared is the world of the scored plan, filled once. No test may write
// to it.
func shared(t testing.TB) *world {
	t.Helper()
	kept.Lock()
	defer kept.Unlock()
	if kept.world == nil {
		w := built(t, plan, kept.dir)
		w.gather(t, w.sources)
		w.follow(t)
		kept.world = w
	}
	return kept.world
}

// asked is what an index says to every question of a world.
func asked(t testing.TB, w *world, r *recall.Recall) []recall.Answer {
	t.Helper()
	var got []recall.Answer
	for _, q := range w.made.Questions() {
		got = append(got, find(t, r, terms(q), q.Span))
	}
	return got
}

// sharedAnswers are what the shared world says, asked once.
func sharedAnswers(t testing.TB) []recall.Answer {
	t.Helper()
	w := shared(t)
	kept.Lock()
	defer kept.Unlock()
	if kept.answers == nil {
		kept.answers = asked(t, w, w.recall)
	}
	return kept.answers
}

// find asks an index.
func find(
	t testing.TB, r *recall.Recall, words string, span stream.Span,
) recall.Answer {
	t.Helper()
	got, err := r.Find(context.Background(), words, span, every)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// refOf is what the store calls the event with a key.
func refOf(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:16])
}

// refs are the refs of what was found, best first.
func refs(a recall.Answer) []string {
	got := []string{}
	for _, f := range a.Found {
		got = append(got, f.Ref)
	}
	return got
}

// idle are words that ask and do not tell what is asked about.
var idle = strings.Fields(`a an and anyone are at before behind did do does
	each for from give how i it its of old on or that the them they this
	to was way were what when which who why with would had has have`)

// wordsOf is the words of a text, in small letters.
func wordsOf(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// terms are a question's key terms: its words less the idle ones, and
// less those its span already says.
func terms(q generate.Question) string {
	said := slices.Clone(idle)
	for _, who := range q.Span.Who {
		said = append(said, wordsOf(who.Name)...)
	}
	if from := q.Span.From; !from.IsZero() {
		said = append(said, "back", "in")
		said = append(said, wordsOf(from.Format("January 2006"))...)
	}
	keep := func(w string) bool { return slices.Contains(said, w) }
	return strings.Join(slices.DeleteFunc(wordsOf(q.Words), keep), " ")
}
