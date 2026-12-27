// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package archive

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/stream"
	"pgregory.net/rapid"
)

// timed writes a conversation whose turns say the minute they were said.
func timed(id string, minutes ...int) string {
	text := imported(id)
	for _, m := range minutes {
		text += fmt.Sprintf("### 2020-01-02T03:%02d:00  OPERATOR\n\n"+
			"at %d\n\n", m, m)
	}
	return text
}

// copied makes a directory holding one copy of a conversation.
func copied(t testing.TB, name, content string) Dir {
	t.Helper()
	return Dir{put(t, t.TempDir(), "01-window.md", content), name}
}

// joined reads directories that must give one conversation.
func joined(t testing.TB, dirs ...Dir) stream.Source {
	t.Helper()
	var got []stream.Source
	for s, err := range ReadAll(dirs...) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	if len(got) != 1 {
		t.Fatalf("got %d sources", len(got))
	}
	return got[0]
}

// minutes reads back what minute each turn was said, checking positions and
// that each cite's line leads to the turn in one of the directories.
func minutes(t testing.TB, s stream.Source, dirs ...Dir) (got []string) {
	t.Helper()
	for i, item := range turns(t, s) {
		if item.Position != int64(i+1) || !under(t, item, dirs) {
			t.Fatalf("turn %d is out of place: %v", i, item.Event)
		}
		got = append(got, strings.TrimPrefix(words(t, item), "at "))
	}
	return got
}

// under tells whether some directory's file has the turn's words two lines
// under the line its cite names, after the header and a blank.
func under(t testing.TB, item stream.Item, dirs []Dir) bool {
	t.Helper()
	line := item.Event.GetTurn().GetCite().GetLine()
	return slices.ContainsFunc(dirs, func(d Dir) bool {
		data, err := os.ReadFile(filepath.Join(d.Path, "01-window.md"))
		if err != nil {
			t.Fatal(err)
		}
		all := strings.Split(string(data), "\n")
		return int(line)+1 < len(all) && all[line+1] == words(t, item)
	})
}

// TestOverlap checks containment, divergence and repeats, either way round.
//
//	tests: ReadAll, merge
//	behaviour: gives each turn once from two overlapping copies
//	ft:id=karl.archive.overlap.overlap
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestOverlap(t *testing.T) {
	cases := []struct{ one, two, want []int }{
		{[]int{1, 2, 3, 4}, []int{2, 3}, []int{1, 2, 3, 4}},
		{[]int{1, 2, 5}, []int{1, 3, 4}, []int{1, 2, 3, 4, 5}},
		{[]int{1, 2}, []int{3, 4}, []int{1, 2, 3, 4}},
		{[]int{1, 2, 2, 3}, []int{2, 3}, []int{1, 2, 2, 3}},
		{[]int{2, 2}, []int{2, 2, 2}, []int{2, 2, 2}},
		// A copy's own order outweighs the times.
		{[]int{9, 1}, []int{9, 5}, []int{9, 1, 5}},
		// Copies that disagree still give each turn once.
		{[]int{1, 2}, []int{2, 1}, []int{1, 2}},
	}
	for _, c := range cases {
		a := copied(t, "", timed("conv-a", c.one...))
		b := copied(t, "", timed("conv-a", c.two...))
		want := strings.Fields(strings.Trim(fmt.Sprint(c.want), "[]"))
		for _, dirs := range [][]Dir{{a, b}, {b, a}} {
			got := minutes(t, joined(t, dirs...), dirs...)
			if !slices.Equal(got, want) {
				t.Errorf("%v with %v: got %v", c.one, c.two, got)
			}
		}
	}
}

// TestParts cuts two copies from one run of turns, and wants the run back.
//
//	tests: ReadAll, merge
//	behaviour: rebuilds a conversation from two partial copies
//	ft:id=karl.archive.overlap.parts
//	ft:role=property
//	ft:inputs=seeded-rng:rapid
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=TestOneCopyUnreadable
//	added: 2026-12-22
func TestParts(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		var one, two, all []int
		for m, in := range rapid.SliceOfN(
			rapid.IntRange(1, 3), 0, 20).Draw(rt, "in") {
			all = append(all, m)
			if in&1 != 0 {
				one = append(one, m)
			}
			if in&2 != 0 {
				two = append(two, m)
			}
		}
		dirs := []Dir{copied(t, "", timed("conv-a", one...)),
			copied(t, "", timed("conv-a", two...))}
		got := minutes(t, joined(t, dirs...), dirs...)
		if fmt.Sprint(got) != fmt.Sprint(all) {
			rt.Fatalf("got %v from %v and %v", got, one, two)
		}
	})
}

// names are the names a source gives, in order.
func names(t testing.TB, s stream.Source) (got []string) {
	t.Helper()
	for _, item := range items(t, s) {
		if item.Event.HasName() {
			got = append(got, item.Event.GetName().GetText())
		}
	}
	return got
}

// TestTwoNames checks that both names are given, the later directory's
// last, and that the stamp follows the files and names.
//
//	tests: ReadAll
//	behaviour: gives both agent names, the later directory's last
//	ft:id=karl.archive.overlap.two_names
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=TestNoNames
//	added: 2026-12-22
func TestTwoNames(t *testing.T) {
	a := copied(t, "one", timed("conv-a", 1))
	b := copied(t, "two", timed("conv-a", 2))
	first := joined(t, a, b)
	swapped := joined(t, b, a)
	// A name is said of the conversation, and of no line in it.
	for _, item := range items(t, first) {
		if item.Event.HasName() &&
			item.Event.GetName().GetCite().HasLine() {
			t.Error("a name cites a line", item.Event)
		}
	}
	if !slices.Equal(names(t, first), []string{"one", "two"}) ||
		!slices.Equal(names(t, swapped), []string{"two", "one"}) {
		t.Fatalf("got %v %v", names(t, first), names(t, swapped))
	}
	if first.Stamp != joined(t, a, b).Stamp || first.Stamp == swapped.Stamp ||
		first.Stamp == joined(t, a).Stamp {
		t.Fatal("stamp")
	}
	same := Dir{b.Path, "one"}
	if got := names(t, joined(t, a, same)); !slices.Equal(got,
		[]string{"one"}) {
		t.Fatalf("got %v", got)
	}
	put(t, b.Path, "01-window.md", timed("conv-a", 3))
	if joined(t, a, b).Stamp == first.Stamp {
		t.Fatal("the second directory is not in the stamp")
	}
}

// ids reads directories and lists the conversations and the errors.
func ids(dirs ...Dir) (got []string, errs []error) {
	for s, err := range ReadAll(dirs...) {
		if err != nil {
			errs = append(errs, err)
			continue
		}
		got = append(got, s.Session.About.GetId())
	}
	return got, errs
}

// TestOneCopyUnreadable checks that nothing is given short when one
// directory, or one file of it, cannot be read.
//
//	tests: ReadAll
//	behaviour: gives nothing short when a copy cannot be read
//	anti-test of: TestOverlap
//	ft:id=karl.archive.overlap.one_copy_unreadable
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestOneCopyUnreadable(t *testing.T) {
	a := Dir{Path: put(t, t.TempDir(), "01-window.md", timed("conv-a", 1),
		"02-window.md", timed("conv-b", 1))}
	bad := strings.Replace(timed("conv-a", 2), "### 2020-01", "### 2020-13", 1)
	got, errs := ids(a, copied(t, "", bad))
	if !slices.Equal(got, []string{"conv-b"}) || len(errs) != 1 {
		t.Fatalf("got %v, errors %v", got, errs)
	}
	absent := Dir{Path: filepath.Join(t.TempDir(), "absent")}
	for _, dirs := range [][]Dir{
		{a, absent}, {a, copied(t, "", "junk")},
	} {
		got, errs := ids(dirs...)
		if len(got) != 0 || len(errs) != 1 {
			t.Fatalf("got %v, errors %v", got, errs)
		}
	}
}

// TestEmptyOfSeveral checks that one directory of several with no window
// files yields nothing, and that a lone empty one is no error.
//
//	tests: ReadAll
//	behaviour: refuses an empty directory among several, not a lone one
//	ft:id=karl.archive.overlap.empty_of_several
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestEmptyOfSeveral(t *testing.T) {
	a := copied(t, "", timed("conv-a", 1))
	empty := Dir{Path: put(t, t.TempDir(), "notes.md", "junk")}
	for _, dirs := range [][]Dir{{a, empty}, {empty, a}} {
		got, errs := ids(dirs...)
		if len(got) != 0 || len(errs) != 1 ||
			!strings.Contains(errs[0].Error(), empty.Path) {
			t.Fatalf("got %v, errors %v", got, errs)
		}
	}
	if got, errs := ids(empty); len(got) != 0 || len(errs) != 0 {
		t.Fatalf("got %v, errors %v", got, errs)
	}
}
