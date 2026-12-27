// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

// How a call was spelled, and an event's words taken, before each was made
// to hold little of a large one. They are what the present ones are held
// to.

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// oldSpelling is what one call's input names.
type oldSpelling struct {
	// acted are the paths it acts on, and said those it only mentions, as
	// written and tidied. ran are those in what it runs, until settled.
	// Any may repeat.
	acted, ran, said []string
	// patch are the files a patch in it says it changes.
	patch []string
	// keyed says an argument's key said what it acts on or runs.
	keyed bool
	// dir is the directory the call says it runs in, or empty.
	dir string
	// moves says it goes to another directory part way.
	moves bool
}

// spelled reads a call's input. Input that is not JSON, as what is cut
// short is not, is one argument with no key.
func oldSpelled(input string) oldSpelling {
	var s oldSpelling
	var decoded any
	if err := json.Unmarshal([]byte(input), &decoded); err != nil {
		s.take("", input)
	} else {
		s.walk("", decoded)
	}
	s.settle()
	return s
}

// settle decides which of what was named the call acts on.
func (s *oldSpelling) settle() {
	switch {
	case s.keyed:
		s.acted = append(s.acted, s.ran...)
		s.said = append(s.said, s.patch...)
	case len(s.patch) > 0:
		s.acted = s.patch
	default:
		s.acted, s.said = s.said, nil
	}
	s.ran = nil
}

// walk takes every string in a decoded value, with the key it is under.
func (s *oldSpelling) walk(key string, v any) {
	switch v := v.(type) {
	case string:
		s.take(key, v)
	case []any:
		for _, each := range v {
			s.walk(key, each)
		}
	case map[string]any:
		for k, each := range v {
			s.walk(k, each)
		}
	}
}

// take reads one argument.
func (s *oldSpelling) take(key, value string) {
	last := lastWord(key)
	key = strings.ToLower(key)
	if key == "cwd" || key == "workdir" {
		s.dir = tidy(value)
	}
	value = strings.ReplaceAll(value, "${HOME}", "$HOME")
	switch {
	case slices.Contains(subjects, last):
		s.subject(value)
	case slices.Contains(commands, last):
		s.keyed = true
		s.other(&s.ran, &s.ran, key, value)
	default:
		s.other(&s.said, &s.patch, key, value)
	}
}

// other reads an argument that is not itself a path: its words and what it
// quotes go into one list, and what a patch in it changes into another.
func (s *oldSpelling) other(into, changed *[]string, key, value string) {
	for _, word := range []string{"path", "file", "dir", "cwd"} {
		if strings.Contains(key, word) {
			s.whole(into, value)
			break
		}
	}
	s.words(into, value)
	s.quotes(into, value)
	oldPatches(changed, value)
}

// subject reads an argument that says what the call acts on. It is that
// path, or those words. With a space in it, it is the whole that is acted
// on, and its words are only mentioned.
func (s *oldSpelling) subject(value string) {
	had := len(s.acted)
	s.whole(&s.acted, value)
	into := &s.acted
	if strings.ContainsFunc(value, unicode.IsSpace) {
		into = &s.said
	}
	s.words(into, value)
	s.keyed = s.keyed || len(s.acted) > had
}

// words takes each word of an argument.
func (s *oldSpelling) words(into *[]string, value string) {
	for _, word := range strings.FieldsFunc(value, between) {
		s.moves = s.moves || slices.Contains(movers, word)
		oldAdd(into, word)
	}
}

// whole takes a value as one path, if it can be one.
func (s *oldSpelling) whole(into *[]string, value string) {
	if !strings.ContainsAny(value, "\n\r") {
		oldAdd(into, value)
	}
}

// quotes takes what each pair of quotes on a line holds.
func (s *oldSpelling) quotes(into *[]string, value string) {
	for _, mark := range []string{`"`, "'"} {
		parts := strings.Split(value, mark)
		for i := 1; i < len(parts)-1; i++ {
			s.whole(into, parts[i])
		}
	}
}

// oldPatches takes the files a patch says it changes.
func oldPatches(into *[]string, value string) {
	for line := range strings.SplitSeq(value, "\n") {
		oldPatchLine(into, strings.TrimRight(line, "\r"))
	}
}

// oldPatchLine takes the file one line of a patch names, if it names one.
func oldPatchLine(into *[]string, line string) {
	for _, start := range patched {
		if name, found := strings.CutPrefix(line, start); found {
			oldAdd(into, name)
		}
	}
}

// oldAdd keeps one path. Digits alone are a count or a line, and no name.
func oldAdd(into *[]string, written string) {
	if p := tidy(written); p != "" && strings.ContainsFunc(p, lettered) {
		*into = append(*into, p)
	}
}

// oldWords is what an event says. A call's input and a result's content are
// JSON, so only their values are kept. What is cut short is not JSON, and
// is taken as it is.
func oldWords(e *vulturev1.Event) string {
	text := written(e)
	if !e.HasCall() && !e.HasResult() || !json.Valid([]byte(text)) {
		return text
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(text)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return text
	}
	return strings.Join(values(nil, value), "\n")
}

// values appends the strings and numbers in a decoded value, taking an
// object's in the order of their keys.
func values(into []string, v any) []string {
	switch v := v.(type) {
	case string:
		return append(into, v)
	case json.Number:
		return append(into, v.String())
	case []any:
		for _, each := range v {
			into = values(into, each)
		}
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			into = values(into, v[key])
		}
	}
	return into
}

// oldIndexed is what of an event was searched.
func oldIndexed(e *vulturev1.Event) string {
	if !slices.Contains(searched, stream.KindOf(e)) {
		return ""
	}
	if e.HasCall() {
		return strings.TrimSpace(e.GetCall().GetTool() + " " + oldWords(e))
	}
	return oldWords(e)
}

// indexed is what of an event is searched.
func indexed(e *vulturev1.Event) string {
	text, _ := taken(e)
	return text
}

// names are the names a call acts on, or those it mentions, in order.
func (s spelling) names(is mark) []string {
	var all []string
	for name, m := range s.met {
		if m&is != 0 {
			all = append(all, name)
		}
	}
	slices.Sort(all)
	return all
}
