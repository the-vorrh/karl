package recall

import "strings"

// What an option of a program takes after it.
type takes uint8

// Nothing, a value, a value only when joined to it by =, a pattern, a file
// that is read, two values, or a name and a file that is read.
const (
	nothing takes = iota
	value
	joinedValue
	pattern
	file
	two
	nameFile
)

// program is what a program that may only read can be given. An option not
// named here could do anything.
type program struct {
	// short are the one-letter options that take nothing, and long the
	// others, by name with their dashes.
	short string
	with  map[byte]takes
	long  map[string]takes
	// counts says a number may stand as an option, as in head -5.
	counts bool
}

// longs names options that all take the same.
func longs(t takes, names string, into map[string]takes) map[string]takes {
	if into == nil {
		into = map[string]takes{}
	}
	for name := range strings.FieldsSeq(names) {
		into["--"+name] = t
	}
	return into
}

// The long options that take nothing, of grep, rg and jq.
const (
	grepLongs = "line-number recursive ignore-case count " +
		"files-with-matches fixed-strings extended-regexp " +
		"perl-regexp only-matching no-filename with-filename " +
		"word-regexp invert-match text null-data no-messages quiet"
	rgLongs = "no-heading heading json hidden fixed-strings " +
		"ignore-case case-sensitive smart-case line-number " +
		"no-line-number files-with-matches files-without-match " +
		"count count-matches files no-ignore only-matching " +
		"word-regexp invert-match no-filename with-filename " +
		"multiline text null stats trim"
	jqLongs = "raw-output compact-output exit-status slurp " +
		"null-input sort-keys join-output raw-input tab " +
		"monochrome-output"
)

// jqTakes are jq's long options.
func jqTakes() map[string]takes {
	all := longs(nothing, jqLongs, nil)
	longs(value, "indent", all)
	longs(file, "from-file", all)
	longs(two, "arg argjson", all)
	return longs(nameFile, "slurpfile rawfile", all)
}

// programs are those that may only read, and what of them does.
var programs = map[string]program{
	"cat": {short: "nbsAvetuET"},
	"head": {short: "qvz", with: map[byte]takes{'n': value, 'c': value},
		long: longs(value, "lines bytes", nil), counts: true},
	"tail": {short: "qvzfFr",
		with: map[byte]takes{'n': value, 'c': value},
		long: longs(value, "lines bytes", nil), counts: true},
	"wc": {short: "lwcmL", long: longs(nothing, "lines words chars", nil)},
	"ls": {short: "aAbcCdfFgGhHikLlmnopqrRsStTuUvwx1@",
		long: longs(joinedValue, "color", nil)},
	"cut": {short: "sn", with: map[byte]takes{'d': value, 'f': value,
		'c': value, 'b': value},
		long: longs(value, "delimiter fields characters bytes", nil)},
	"tr": {short: "dscCt"},
	"uniq": {short: "cdui", with: map[byte]takes{'f': value, 's': value,
		'w': value}},
	"sort": {short: "unrhVfbdgiMscz",
		with: map[byte]takes{'k': value, 't': value, 'S': value},
		long: longs(nothing,
			"reverse numeric-sort unique human-numeric-sort", nil)},
	"grep": {short: "ivnrRlLcowxqsHhEFPGzaIbZ",
		with: map[byte]takes{'e': pattern, 'f': file, 'A': value,
			'B': value, 'C': value, 'm': value},
		long: longs(value, "max-count context after-context "+
			"before-context include exclude exclude-dir label",
			longs(joinedValue, "color colour",
				longs(nothing, grepLongs, nil))),
		counts: true},
	"rg": {short: "niloFwSHNuvcqaLsxIPzU.",
		with: map[byte]takes{'e': pattern, 'f': file, 'g': value,
			't': value, 'T': value, 'A': value, 'B': value,
			'C': value, 'm': value, 'M': value, 'j': value,
			'r': value, 'd': value},
		long: longs(value, "glob type type-not max-count context "+
			"after-context before-context max-columns max-depth "+
			"sort sortr color colors threads replace iglob",
			longs(nothing, rgLongs, nil))},
	"jq": {short: "rcensSRjMCaH",
		with: map[byte]takes{'f': file}, long: jqTakes()},
	"sed": {short: "nEr", with: map[byte]takes{'e': pattern},
		long: longs(nothing, "quiet silent regexp-extended", nil)},
}

// argued is what a program was given, its options told apart.
type argued struct {
	// plain are the arguments that are no option's, files those of
	// options that name a file read, and patterns those of options that
	// give what to look for.
	plain, files, patterns []string
	// options are the letters and names met.
	options []string
}

// options tells a program's arguments apart. ok is false at one it does
// not know.
func (p program) options(args []string) (g argued, ok bool) {
	next := func(i *int) (string, bool) {
		if *i+1 >= len(args) {
			return "", false
		}
		*i++
		return args[*i], true
	}
	take := func(t takes, joined string, has bool, i *int) bool {
		if t == nothing || t == joinedValue {
			return t == joinedValue || !has
		}
		if !has {
			if joined, has = next(i); !has {
				return false
			}
		}
		switch t {
		case pattern:
			g.patterns = append(g.patterns, joined)
		case file:
			g.files = append(g.files, joined)
		case two, nameFile:
			second, has := next(i)
			if !has {
				return false
			}
			if t == nameFile {
				g.files = append(g.files, second)
			}
		}
		return true
	}
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "--":
			g.plain = append(g.plain, args[i+1:]...)
			return g, true
		case strings.HasPrefix(arg, "--"):
			name, joined, has := strings.Cut(arg, "=")
			t, known := p.long[name]
			if !known || !take(t, joined, has, &i) {
				return g, false
			}
			g.options = append(g.options, name)
		case len(arg) > 1 && arg[0] == '-':
			for j := 1; j < len(arg); j++ {
				c := arg[j]
				if t, has := p.with[c]; has {
					rest := arg[j+1:]
					if !take(t, rest, rest != "", &i) {
						return g, false
					}
					g.options = append(g.options, string(c))
					break
				}
				if strings.IndexByte(p.short, c) >= 0 {
					g.options = append(g.options, string(c))
					continue
				}
				if !p.counts || c < '0' || c > '9' {
					return g, false
				}
			}
		case arg == "-":
		default:
			g.plain = append(g.plain, arg)
		}
	}
	return g, true
}

// has reports whether any of these options was given.
func (g argued) has(names ...string) bool {
	for _, o := range g.options {
		for _, name := range names {
			if o == name {
				return true
			}
		}
	}
	return false
}

// reads is the files a command of a line reads. ok is false when it does
// more than read, or may.
func reads(
	name string, args []string, piped bool,
) (targets []string, ok bool) {
	switch name {
	case "echo":
		return nil, true
	case "printf":
		// With -v it sets a variable, which the line may then use.
		return nil, len(args) == 0 || args[0] != "-v"
	case "find":
		return findReads(args)
	}
	p, known := programs[name]
	if !known {
		return nil, false
	}
	g, ok := p.options(args)
	if !ok {
		return nil, false
	}
	files := g.plain
	// The first plain argument of these says what to look for or do,
	// unless an option did.
	first := func() (string, bool) {
		if len(files) == 0 {
			return "", false
		}
		s := files[0]
		files = files[1:]
		return s, true
	}
	here := false
	switch name {
	case "grep", "rg":
		if len(g.patterns) == 0 && !g.has("f", "--files") {
			if _, has := first(); !has {
				return nil, false
			}
		}
		// These look through the folder they are in, unless fed.
		here = !piped &&
			(name == "rg" || g.has("r", "R", "--recursive"))
	case "jq":
		if !g.has("f", "--from-file") {
			if _, has := first(); !has {
				return nil, false
			}
		}
	case "sed":
		scripts := g.patterns
		if len(scripts) == 0 {
			s, has := first()
			if !has {
				return nil, false
			}
			scripts = []string{s}
		}
		for _, s := range scripts {
			if !printing(s) {
				return nil, false
			}
		}
	case "tr":
		return nil, true
	case "uniq":
		// The second file is one it writes.
		if len(files) > 1 {
			return nil, false
		}
	}
	targets = append(g.files, files...)
	if here && len(files) == 0 {
		targets = append(targets, ".")
	}
	return targets, true
}

// findWords are the words of an expression of find that only look, and how
// many arguments follow each.
var findWords = map[string]int{
	"-name": 1, "-iname": 1, "-path": 1, "-ipath": 1, "-type": 1,
	"-maxdepth": 1, "-mindepth": 1, "-mtime": 1, "-mmin": 1,
	"-size": 1, "-regex": 1, "-iregex": 1, "-newer": 1, "-printf": 1,
	"-print": 0, "-print0": 0, "-o": 0, "-or": 0, "-a": 0, "-and": 0,
	"-not": 0, "!": 0, "(": 0, ")": 0, "-empty": 0, "-prune": 0,
	"-follow": 0, "-depth": 0,
}

// findReads is what a find reads: where it starts, and any file it compares
// with.
func findReads(args []string) (targets []string, ok bool) {
	i := 0
	for i < len(args) && (args[i] == "-H" || args[i] == "-L" ||
		args[i] == "-P") {
		i++
	}
	for ; i < len(args) && !strings.HasPrefix(args[i], "-") &&
		args[i] != "!" && args[i] != "("; i++ {
		targets = append(targets, args[i])
	}
	if len(targets) == 0 {
		targets = []string{"."}
	}
	for ; i < len(args); i++ {
		n, known := findWords[args[i]]
		if !known || i+n >= len(args) {
			return nil, false
		}
		if args[i] == "-newer" {
			targets = append(targets, args[i+1])
		}
		i += n
	}
	return targets, true
}

// addressed are what an address of sed is written with, but for patterns.
const addressed = "0123456789$,+~! \t"

// printing reports whether a script of sed only chooses lines and changes
// what it prints: it writes no file and runs nothing.
func printing(script string) bool {
	s := script
	// past reads on to the next mark that no backslash makes plain.
	past := func(mark byte) bool {
		for i := 0; i < len(s); i++ {
			switch s[i] {
			case '\\':
				i++
			case mark:
				s = s[i+1:]
				return true
			}
		}
		return false
	}
	for {
		s = strings.TrimLeft(s, " \t;\n{}")
		if s == "" {
			return true
		}
		// The address: numbers, $, patterns, ranges and !.
		for s != "" {
			if s[0] == '/' {
				s = s[1:]
				if !past('/') {
					return false
				}
				continue
			}
			if !strings.ContainsRune(addressed, rune(s[0])) {
				break
			}
			s = s[1:]
		}
		if s == "" {
			return false
		}
		c := s[0]
		s = s[1:]
		switch {
		case strings.IndexByte("pPdDqQ=nNhHgGxl{}", c) >= 0:
		case c == 's' || c == 'y':
			if s == "" || s[0] == '\\' || s[0] == '\n' {
				return false
			}
			mark := s[0]
			s = s[1:]
			// The pattern, and then what takes its place.
			for range 2 {
				if !past(mark) {
					return false
				}
			}
			s = strings.TrimLeft(s, "gpiImM0123456789")
		default:
			return false
		}
		// Nothing but the end of the command may follow.
		if s != "" && !strings.ContainsRune(" \t;\n}{", rune(s[0])) {
			return false
		}
	}
}
