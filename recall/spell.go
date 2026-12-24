package recall

import (
	"path"
	"slices"
	"strings"
	"unicode"
)

// A call names a path when it is one of the call's arguments, or one of the
// words of one. Words are runs of letters, digits and _ - . / @ + ~ $ %, so
// a space, a quote, a colon, an equals sign or a bracket ends one.
//
// An argument whose key speaks of a path or file is also taken whole, as is
// whatever is between quotes, and the rest of a line of a patch that says
// which file it changes. So a name with spaces is found.
//
// What a call acts on is apart from what it only mentions. With arguments
// whose keys speak of a path, a file or a command, it acts on what those
// name, and the rest, such as a description, is mentioned. With none, but
// a patch, it acts on the files the patch says, and otherwise on all.

// longest is the most bytes a path has. What is longer is not one.
const longest = 512

// patched begin the lines of a patch that name the file it changes.
var patched = []string{
	"*** Add File: ", "*** Update File: ", "*** Delete File: ",
	"*** Move to: ",
}

// movers are words after which a command is somewhere else.
var movers = []string{"cd", "pushd", "-C", "--directory"}

// subjects are the last words of keys that say what a call acts on, as in
// file_path, notebookPath and paths.
var subjects = []string{
	"path", "paths", "file", "files", "filename", "filenames",
	"filepath", "filepaths",
}

// commands are the last words of keys that say what a call runs.
var commands = []string{"command", "commands", "cmd", "script", "shell"}

// mark says of a name where an input has it, and once settled what the call
// does with it.
type mark uint8

// Where a name is met: in an argument that says what the call acts on, in
// what it runs, in any other, or as a file a patch says it changes.
const (
	asSubject mark = 1 << iota
	asRun
	asSaid
	asPatched
)

// What a settled name is: acted on, or only mentioned, or both.
const (
	isActed mark = 1 << iota
	isSaid
)

// spelling is what one call's input names.
type spelling struct {
	// met are the names, as written and tidied, each once however often
	// the input has it. A name may point into the input.
	met map[string]mark
	// keyed says an argument's key said what it acts on or runs.
	keyed bool
	// dir is the directory the call says it runs in, or empty.
	dir string
	// moves says it goes to another directory part way.
	moves bool
	// reads is what the call reads, when looks says it only reads.
	reads reading
	looks bool
}

// spelled reads a call's input. Input that is not JSON, as what is cut
// short is not, is one argument with no key.
func spelled(input string) spelling {
	tree, large, ok := parsed(input)
	return spelledOf(input, tree, ok && !large)
}

// spelledOf reads a call's input, decoded if it can be. A number too
// large for Go makes it not, as the standard decoder has it.
func spelledOf(input string, tree any, ok bool) spelling {
	s := spelling{met: map[string]mark{}}
	if ok {
		s.walk("", tree)
	} else {
		s.take("", input)
	}
	s.settle()
	return s
}

// settle decides which of what was named the call acts on.
func (s *spelling) settle() {
	met := mark(0)
	for _, m := range s.met {
		met |= m
	}
	// With nothing to say what it acts on, it acts on what a patch in it
	// changes, and with no patch on all.
	acts, says := asSaid, mark(0)
	switch {
	case s.keyed || met&asSubject != 0:
		acts, says = asSubject|asRun, asSaid|asPatched
	case met&asPatched != 0:
		acts, says = asPatched, asSaid
	}
	for name, m := range s.met {
		is := mark(0)
		if m&acts != 0 {
			is = isActed
		}
		if m&says != 0 {
			is |= isSaid
		}
		s.met[name] = is
	}
}

// walk takes every string in a decoded value, with the key it is under.
func (s *spelling) walk(key string, v any) {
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
func (s *spelling) take(key, value string) {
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
		s.other(asRun, asRun, key, value)
	default:
		s.other(asSaid, asPatched, key, value)
	}
}

// other reads an argument that is not itself a path: its words and what it
// quotes as one thing, and what a patch in it changes as another.
func (s *spelling) other(as, changed mark, key, value string) {
	for _, word := range []string{"path", "file", "dir", "cwd"} {
		if strings.Contains(key, word) {
			s.whole(as, value)
			break
		}
	}
	s.words(as, value)
	s.quotes(as, value)
	s.patches(changed, value)
}

// subject reads an argument that says what the call acts on. It is that
// path, or those words. With a space in it, it is the whole that is acted
// on, and its words are only mentioned.
func (s *spelling) subject(value string) {
	s.whole(asSubject, value)
	as := asSubject
	if strings.ContainsFunc(value, unicode.IsSpace) {
		as = asSaid
	}
	s.words(as, value)
}

// words takes each word of an argument.
func (s *spelling) words(as mark, value string) {
	for word := range strings.FieldsFuncSeq(value, between) {
		s.moves = s.moves || slices.Contains(movers, word)
		s.add(as, word)
	}
}

// lastWord is the last of the words a key is made of, in small letters,
// where an underscore, a dash, a dot or a capital begins one.
func lastWord(key string) string {
	from, small := 0, false
	for i, r := range key {
		switch {
		case r == '_' || r == '-' || r == '.':
			from = i + 1
		case unicode.IsUpper(r) && small:
			from = i
		}
		small = unicode.IsLower(r)
	}
	return strings.ToLower(key[from:])
}

// between reports whether a rune ends a word.
func between(r rune) bool {
	named := unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
	return !named && !strings.ContainsRune("_-./@+~$%", r)
}

// whole takes a value as one path, if it can be one.
func (s *spelling) whole(as mark, value string) {
	if !strings.ContainsAny(value, "\n\r") {
		s.add(as, value)
	}
}

// lettered reports whether a rune is a letter or starts a path, without
// one of which a word is a number or punctuation.
func lettered(r rune) bool {
	return unicode.IsLetter(r) || r == '/'
}

// quotes takes what each pair of quotes on a line holds: every part
// between two marks, so all but the first and the last.
func (s *spelling) quotes(as mark, value string) {
	for _, quote := range []string{`"`, "'"} {
		held, before := "", 0
		for part := range strings.SplitSeq(value, quote) {
			if before > 1 {
				s.whole(as, held)
			}
			held, before = part, before+1
		}
	}
}

// patches takes the files a patch says it changes.
func (s *spelling) patches(as mark, value string) {
	for line := range strings.SplitSeq(value, "\n") {
		s.patchLine(as, strings.TrimRight(line, "\r"))
	}
}

// patchLine takes the file one line of a patch names, if it names one.
func (s *spelling) patchLine(as mark, line string) {
	for _, start := range patched {
		if name, found := strings.CutPrefix(line, start); found {
			s.add(as, name)
		}
	}
}

// add keeps one path. Digits alone are a count or a line, and no name.
func (s *spelling) add(as mark, written string) {
	if p := tidy(written); p != "" && strings.ContainsFunc(p, lettered) {
		s.met[p] |= as
	}
}

// tidy writes a path one way: with no dot steps or doubled slashes, and
// without the full stops and slashes a sentence or a pattern leaves after.
// It is empty for what can be no path.
func tidy(written string) string {
	p := strings.TrimRight(written, "./")
	if p == "" || len(p) > longest || strings.ContainsRune(p, 0) {
		return ""
	}
	// Two slashes start an address or a comment, and not a path.
	if strings.HasPrefix(p, "//") {
		p = strings.TrimLeft(p, "/")
	}
	// It ends in a name, so cleaning never leaves only dots or a slash.
	return path.Clean(p)
}

// homed cuts what stands for a home or a variable from a path's front, and
// reports whether there was any. Where such a path is cannot be known.
func homed(p string) (rest string, was bool) {
	if !strings.HasPrefix(p, "~") && !strings.HasPrefix(p, "$") {
		return p, false
	}
	_, rest, _ = strings.Cut(p, "/")
	return rest, true
}
