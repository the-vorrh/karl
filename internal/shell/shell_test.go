// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package shell

import (
	"fmt"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// spelt writes commands as their words between brackets, a piped one after
// a bar.
func spelt(all []Command) string {
	var out strings.Builder
	for _, c := range all {
		if c.Piped {
			out.WriteString("|")
		}
		fmt.Fprintf(&out, "%q", c.Words)
	}
	return out.String()
}

// TestLinesAreReadAsCommands reads lines of the kinds agents write.
//
//	tests: Commands
//	behaviour: gives each command of a line with its words, as the program
//	gets them
//	ft:id=karl.internal.shell.read
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestLinesAreReadAsCommands(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"":                         "",
		"ls":                       `["ls"]`,
		"  a  b\tc ; d\n\n":        `["a" "b" "c"]["d"]`,
		"a && b || c":              `["a"]["b"]["c"]`,
		"a |\n b":                  `["a"]|["b"]`,
		"a \\\n  b":                `["a" "b"]`,
		`grep 'a b' "c d" e\ f ''`: `["grep" "a b" "c d" "e f" ""]`,
		`echo "a\"b\\c\nd"`:        `["echo" "a\"b\\c\\nd"]`,
		`grep 'x$' y$ "z$"`:        `["grep" "x$" "y$" "z$"]`,
		"a # b; c\nd e#f":          `["a"]["d" "e#f"]`,
		"a 2>/dev/null >/dev/null 2>&1 1>>/dev/null &>/dev/null": `["a"]`,
		"a>/dev/null|b":                 `["a"]|["b"]`,
		"a x2 >&2":                      `["a" "x2"]`,
		"A=1 B='2 3' a C=4":             `["a" "C=4"]`,
		`"A=1" x`:                       `["A=1" "x"]`,
		`T=/a/b; cat $T/c "${T}d"`:      `["cat" "/a/b/c" "/a/bd"]`,
		`T=/a && U=$T/b; cat "$U" '$U'`: `["cat" "/a/b" "$U"]`,
		`T="a b"; cat "$T"`:             `["cat" "a b"]`,
		`cat $HOME/a "${HOME}/b"`:       `["cat" "~/a" "~/b"]`,
		"HOME=/x; cat $HOME/a":          `["cat" "/x/a"]`,
		"ls *.go ~/x/{}":                "",
		"ls *.go ~/x":                   `["ls" "*.go" "~/x"]`,
	} {
		all, ok := Commands(line)
		if got := spelt(all); got != want || ok != (want != "" ||
			strings.TrimSpace(line) == "") {
			t.Errorf("%q: %v %s, want %s", line, ok, got, want)
		}
	}
}

// TestWhatIsNotUnderstoodGivesNothing reads lines that do more than the
// reading knows, or may.
//
//	tests: Commands
//	behaviour: says a line is not understood rather than read part of it
//	anti-test of: TestLinesAreReadAsCommands
//	ft:id=karl.internal.shell.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestWhatIsNotUnderstoodGivesNothing(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"a $(b)", "a `b`", `a "$(b)"`, "a \"`b`\"", "(a)", "{ a; }",
		"a <b", "a <<E\nx\nE", "a <<<b", "a >b", "a >>b", "a 2>b",
		"a >|b", "a >/dev/nullx", "a &", "a & b", "a |& b", "a;;",
		"a |", "a &&", "a ||\n", "| a", "&& a", "a | | b", "a | ; b",
		"a $X", `a "$X"`, "a ${X}", "a $1", "a $?", "a $'b'", `a $"b"`,
		"a ${X", "a ${}", "$X a", `X=a; $X b`, `X=a; "${X}" b`,
		"X='a b'; c $X", "X='*'; c $X", "X=a | b", "b | X=a",
		"a || X=1; b $X", "X=a b $X", "a 'b", `a "b`, `a \`,
		strings.Repeat("a ", Longest),
	} {
		if all, ok := Commands(line); ok || all != nil {
			t.Errorf("%.40q was read as %s", line, spelt(all))
		}
	}
}

// TestAnyBytesAreReadOrRefused reads lines made of the marks a shell means
// something by.
//
//	tests: Commands
//	behaviour: reads or refuses any line, and never gives a command with no
//	program
//	ft:id=karl.internal.shell.any
//	ft:role=property
//	ft:inputs=seeded-rng:rapid
//	ft:constraints=property
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestAnyBytesAreReadOrRefused(t *testing.T) {
	t.Parallel()
	marks := []string{"a", "=", " ", "\n", ";", "&", "|", ">", "<", "'",
		`"`, `\`, "$", "{", "}", "(", ")", "#", "`", "1", "/dev/null"}
	rapid.Check(t, func(rt *rapid.T) {
		line := strings.Join(rapid.SliceOfN(rapid.SampledFrom(marks), 0,
			24).Draw(rt, "line"), "")
		all, ok := Commands(line)
		if !ok && all != nil {
			rt.Fatal("refused and read", line)
		}
		for _, c := range all {
			if len(c.Words) == 0 {
				rt.Fatalf("%q has a command of nothing", line)
			}
		}
	})
}
