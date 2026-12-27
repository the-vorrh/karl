// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// texture gives made events words of real size and a vocabulary that grows.
//
// Its figures are a guess at a coding agent's transcript, scaled to one
// real one: 57.5 MB, 7,035 events and a 4 MB index file, or some 570 bytes
// of index an event. Results are not searched, so they get no words.
//
// Prose is mostly common words, some identifiers and a few things never
// seen twice; code and commands are mostly identifiers. New identifiers
// come less often as more are used, as in Heaps' law.
type texture struct {
	r *rand.Rand
	// common are the ordinary words, met by Zipf's law.
	common []string
	zipf   *rand.Zipf
	// names are the identifiers met so far, and files the paths.
	names, files []string
}

// newTexture starts one.
func newTexture(seed uint64) *texture {
	r := rand.New(rand.NewPCG(seed, seed)) // #nosec G404
	t := &texture{r: r, zipf: rand.NewZipf(r, 1.15, 2, 5999)}
	for range 6000 {
		t.common = append(t.common, t.syllables(1+r.IntN(3)))
	}
	return t
}

// syllables makes a word.
func (t *texture) syllables(n int) string {
	const c, v = "bcdfghklmnprstvw", "aeiou"
	var w strings.Builder
	for range n {
		w.WriteByte(c[t.r.IntN(len(c))])
		w.WriteByte(v[t.r.IntN(len(v))])
		if t.r.IntN(3) == 0 {
			w.WriteByte(c[t.r.IntN(len(c))])
		}
	}
	return w.String()
}

// word is a common word.
func (t *texture) word() string { return t.common[t.zipf.Uint64()] }

// among takes one of some things met so far, or makes a new one, which
// gets rarer as there are more.
func (t *texture) among(had *[]string, make func() string) string {
	n := len(*had)
	if t.r.Float64() < 3*math.Pow(float64(n+1), -0.35) {
		*had = append(*had, make())
		return (*had)[n]
	}
	// The early ones are met the most.
	return (*had)[int(float64(n)*math.Pow(t.r.Float64(), 2))]
}

// name is an identifier.
func (t *texture) name() string {
	return t.among(&t.names, func() string {
		a, b := t.word(), t.word()
		if t.r.IntN(2) == 0 {
			return a + strings.ToUpper(b[:1]) + b[1:]
		}
		return a + "_" + b + t.syllables(1)
	})
}

// file is a path.
func (t *texture) file() string {
	return t.among(&t.files, func() string {
		return "/made/" + t.word() + "/" + t.word() + "/" +
			t.syllables(2) + ".go"
	})
}

// once is something never said again: a hash, a number or a temporary file.
func (t *texture) once() string {
	switch t.r.IntN(3) {
	case 0:
		return fmt.Sprintf("%016x%08x", t.r.Uint64(), t.r.Uint32())
	case 1:
		return fmt.Sprintf("%d", t.r.IntN(10_000_000))
	}
	return fmt.Sprintf("/tmp/%s%d/%s", t.syllables(2), t.r.IntN(1e6),
		t.syllables(3))
}

// write is text of about so many bytes, of identifiers and things said
// once in these shares, and common words for the rest.
func (t *texture) write(bytes int, names, once float64) string {
	var w strings.Builder
	for w.Len() < bytes {
		switch p := t.r.Float64(); {
		case p < names:
			w.WriteString(t.name())
		case p < names+once:
			w.WriteString(t.once())
		default:
			w.WriteString(t.word())
		}
		w.WriteByte(' ')
		if t.r.IntN(14) == 0 {
			w.WriteString("\n")
		}
	}
	return w.String()
}

// size draws a length about a median, with a long tail.
func (t *texture) size(median int) int {
	return int(float64(median) * math.Exp(t.r.NormFloat64()))
}

// dress gives an event words of real size. Results are left as they are.
func (t *texture) dress(e *vulturev1.Event) {
	switch {
	case e.HasTurn() && len(e.GetTurn().GetTexts()) > 0:
		median := 600
		if e.GetTurn().GetRole() == vulturev1.Role_ROLE_USER {
			median = 260
		}
		e.GetTurn().SetTexts([]string{
			t.write(t.size(median), 0.10, 0.02)})
	case e.HasCall():
		tool, args := t.call()
		b, err := json.Marshal(args)
		if err != nil {
			return
		}
		e.GetCall().SetTool(tool)
		e.GetCall().SetInput(string(b))
	}
}

// call is a tool call: half commands, then reads, edits and writes.
func (t *texture) call() (string, map[string]string) {
	switch p := t.r.Float64(); {
	case p < 0.5:
		return "Bash", map[string]string{
			"command": "go test ./" + t.name() + " " +
				t.write(t.size(150), 0.3, 0.1)}
	case p < 0.7:
		return "Read", map[string]string{"file_path": t.file()}
	case p < 0.9:
		return "Edit", map[string]string{"file_path": t.file(),
			"old_string": t.write(t.size(700), 0.45, 0.04),
			"new_string": t.write(t.size(850), 0.45, 0.04)}
	}
	return "Write", map[string]string{"file_path": t.file(),
		"content": t.write(t.size(4200), 0.45, 0.04)}
}
