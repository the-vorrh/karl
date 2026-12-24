// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"slices"
	"strings"
	"testing"
)

// spellings are inputs, and the paths each acts on and then those it only
// mentions, in order and once each.
var spellings = map[string][2][]string{
	`{"file_path":"/a/My Notes/to do.md"}`: {{"/a/My Notes/to do.md"},
		{"/a/My", "Notes/to", "do.md"}},
	`{"command":"go test ./recall/... >out.txt"}`: {{"go", "out.txt",
		"recall", "test"}},
	`{"cmd":["cat","a//b/./c.go:12:5","--file=go.mod;"]}`: {{"--file",
		"a/b/c.go", "cat", "go.mod"}},
	`{"c":"rm 'old file.go' \"x y\" (see z.md)."}`: {{"file.go",
		"old", "old file.go", "rm", "see", "x", "x y", "y", "z.md"}},
	`{"in":"*** Update File: my dir/a.go\r\n+see b.go"}`: {{"my dir/a.go"},
		{"+see", "File", "Update", "b.go", "dir/a.go", "my"}},
	`{"u":"https://made.example/a.go //go:build ${HOME}/x"}`: {{"$HOME/x",
		"build", "go", "https", "made.example/a.go"}},
	`cut short {"file_path":"/a/b c`: {{"/a/b", "c", "cut", "file_path",
		"short"}},
	`{"path":"two\nlines","n":[1,true]}`: {{"lines", "two"}},
	`{"a":". .. / ... - 12 4.5 :"}`:      {},
	`{"filePath":"w.go:7","old":"see go.mod"}`: {{"w.go", "w.go:7"},
		{"go.mod", "see"}},
	`{"paths":["a.go","b.go"],"why":"c.go"}`: {{"a.go", "b.go"},
		{"c.go"}},
	`{"output_file":"log","command":"cat go.mod"}`: {{"cat", "go.mod",
		"log"}},
	`{"command":"rm a.go","description":"drop b.go","timeout":"9s"}`: {
		{"a.go", "rm"}, {"9s", "b.go", "drop"}},
	`{"cmd":["bash","x.sh"],"file_path":"y.md","note":"z.go"}`: {
		{"bash", "x.sh", "y.md"}, {"z.go"}},
	`{"script":"cat 'my file.go'","why":"see"}`: {{"cat", "file.go",
		"my", "my file.go"}, {"see"}},
	`{"path":"src","pattern":"go.mod"}`: {{"src"}, {"go.mod"}},
	`{"file_path":"w.md","content":"*** Add File: z.go"}`: {{"w.md"},
		{"Add", "File", "z.go"}},
	`{"profile":"dev","file_type":"go","command":"rm a.go"}`: {{"a.go",
		"rm"}, {"dev", "go"}},
	`{"file":7,"command":"rm a.go"}`:      {{"a.go", "rm"}},
	`{"workdir":"/w","cmd":"cat a.go"}`:   {{"a.go", "cat"}, {"/w"}},
	`{"workdir":"/w","input":"cat a.go"}`: {{"/w", "a.go", "cat"}},
}

// once is paths in order, each once.
func once(paths []string) []string {
	got := slices.Clone(paths)
	slices.Sort(got)
	return slices.Compact(got)
}

// TestSpelled checks what a call's input names, and which of it the call
// acts on.
//
//	tests: spelled, spelling.settle, spelling.subject, lastWord, tidy
//	behaviour: path arguments are acted on, and then the rest is mentioned
//	ft:id=karl.recall.spell.spelled
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestSpelled(t *testing.T) {
	t.Parallel()
	for input, want := range spellings {
		got := spelled(input)
		acted, said := got.names(isActed), got.names(isSaid)
		if !slices.Equal(acted, want[0]) || !slices.Equal(said, want[1]) {
			t.Errorf("%s:\n acts %q\n says %q", input, acted, said)
		}
	}
	long := strings.Repeat("a", longest+1)
	if got := spelled(`{"path":"` + long + `"}`); len(got.met) != 0 {
		t.Errorf("kept a path of %d names", len(got.met))
	}
}

// TestSpelledWhere checks what a call says of where it runs.
//
//	tests: spelled
//	behaviour: notes a directory given, and a change of directory
//	ft:id=karl.recall.spell.where
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestSpelledWhere(t *testing.T) {
	t.Parallel()
	for input, want := range map[string]spelling{
		`{"workdir":"/a/b/","cmd":"ls"}`: {dir: "/a/b"},
		`{"cwd":"/a"}`:                   {dir: "/a"},
		`{"command":"cd x && ls"}`:       {moves: true},
		`{"command":"git -C x status"}`:  {moves: true},
		`{"command":"cdk deploy -c x"}`:  {},
		`{"command":"abcd"}`:             {},
	} {
		got := spelled(input)
		if got.dir != want.dir || got.moves != want.moves {
			t.Errorf("%s: %q, %v", input, got.dir, got.moves)
		}
	}
}
