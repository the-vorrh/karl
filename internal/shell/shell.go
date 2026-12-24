// Package shell reads a line of shell as the commands it runs, each with
// its words. It reads only what it is sure of: anything else and the line
// is not understood.
//
// Understood are words, with their quotes and backslashes; commands one
// after another, piped, or joined by && and ||; comments; output sent to
// /dev/null or into the other output; and a variable set earlier in the line
// to plain words, put in where it is used.
//
// HOME, unless the line sets it, is put in as ~.
//
// Not understood are substitutions, subshells and braces, input or output
// from or to a file, work in the background, any other variable, and a
// variable as the command.
package shell

import (
	"strings"
)

// Longest is the most bytes of a line that is read.
const Longest = 4 << 10

// ends are the bytes that end a word.
const ends = " \t\r\n;&|"

// Command is one command of a line.
type Command struct {
	// Words are the program and its arguments, as the program gets them,
	// but for the patterns a shell would match against file names.
	Words []string
	// Piped says it reads what the command before it writes.
	Piped bool
}

// Commands reads a line. ok is false when there is anything in it that is
// not understood, and then there are no commands.
func Commands(line string) (all []Command, ok bool) {
	if len(line) > Longest {
		return nil, false
	}
	r := reader{rest: line, set: map[string]string{"HOME": "~"}}
	for r.rest != "" && !r.lost {
		r.step()
	}
	r.end(";")
	if r.lost || r.joined != ";" {
		return nil, false
	}
	return r.all, true
}

// reader is a line part way read.
type reader struct {
	rest string
	lost bool
	all  []Command
	// set has the variables set so far.
	set map[string]string
	// words are those of the command being read, and word the one being
	// read, which there is when begun.
	words []string
	word  strings.Builder
	begun bool
	// plain is how much of the word was written bare from its start,
	// which is where an assignment's name must be.
	plain  int
	quoted bool
	// given says the command's first word came from a variable.
	given bool
	// assigned are the assignments at the head of the command.
	assigned [][2]string
	// joined is what stands between the last command and the next.
	joined string
}

// take moves past n bytes and returns them.
func (r *reader) take(n int) string {
	taken := r.rest[:n]
	r.rest = r.rest[n:]
	return taken
}

// step reads what comes next.
func (r *reader) step() {
	switch c := r.rest[0]; c {
	case ' ', '\t', '\r':
		r.take(1)
		r.finish()
	case '\n', ';':
		r.separate()
	case '&', '|':
		r.operator()
	case '>':
		r.redirect()
	case '<', '(', ')', '{', '}', '`':
		r.lost = true
	case '#':
		if r.begun {
			r.write(r.take(1))
			return
		}
		end := strings.IndexByte(r.rest, '\n')
		if end < 0 {
			end = len(r.rest)
		}
		r.take(end)
	case '\'':
		r.single()
	case '"':
		r.double()
	case '\\':
		r.escape()
	case '$':
		r.expand(false)
	default:
		if !r.quoted && r.plain == r.word.Len() {
			r.plain++
		}
		r.write(r.take(1))
	}
}

// write adds to the word being read.
func (r *reader) write(s string) {
	r.begun = true
	r.word.WriteString(s)
}

// separate ends a command at a semicolon or a new line.
func (r *reader) separate() {
	sep := r.take(1)
	if sep == ";" && strings.HasPrefix(r.rest, ";") {
		r.lost = true
		return
	}
	r.finish()
	// A line may break after what joins two commands.
	if sep == "\n" && len(r.words) == 0 && len(r.assigned) == 0 {
		return
	}
	r.end(";")
}

// operator reads &&, || or |.
func (r *reader) operator() {
	switch {
	case strings.HasPrefix(r.rest, "&>"):
		r.take(1)
		r.redirect()
		return
	case strings.HasPrefix(r.rest, "&&"), strings.HasPrefix(r.rest, "||"):
		r.join(r.take(2))
	case strings.HasPrefix(r.rest, "|") && !strings.HasPrefix(r.rest, "|&"):
		r.join(r.take(1))
	default:
		r.lost = true
	}
}

// join ends a command that another must follow.
func (r *reader) join(with string) {
	r.finish()
	if len(r.words) == 0 && len(r.assigned) == 0 {
		r.lost = true
		return
	}
	r.end(with)
}

// redirect reads where output is sent, which may be nowhere, or into the
// other output.
func (r *reader) redirect() {
	// A digit against the arrow says which output, and is no word.
	if w := r.word.String(); (w == "1" || w == "2") && r.plain == 1 {
		r.drop()
	}
	r.finish()
	r.take(1)
	if strings.HasPrefix(r.rest, ">") {
		r.take(1)
	}
	switch {
	case strings.HasPrefix(r.rest, "&1"), strings.HasPrefix(r.rest, "&2"):
		r.take(2)
	default:
		r.rest = strings.TrimLeft(r.rest, " \t")
		if !strings.HasPrefix(r.rest, "/dev/null") {
			r.lost = true
			return
		}
		r.take(len("/dev/null"))
	}
	// Only something that ends a word may follow.
	if r.rest != "" && !strings.ContainsRune(ends, rune(r.rest[0])) {
		r.lost = true
	}
}

// single reads what single quotes hold, as it is.
func (r *reader) single() {
	held, rest, closed := strings.Cut(r.rest[1:], "'")
	if !closed {
		r.lost = true
		return
	}
	r.rest, r.quoted = rest, true
	r.write(held)
}

// double reads what double quotes hold.
func (r *reader) double() {
	r.take(1)
	r.quoted = true
	r.write("")
	for r.rest != "" && !r.lost {
		switch r.rest[0] {
		case '"':
			r.take(1)
			return
		case '`':
			r.lost = true
		case '$':
			r.expand(true)
		case '\\':
			// In double quotes a backslash makes plain only these.
			if len(r.rest) > 1 &&
				strings.IndexByte("\"\\$`\n", r.rest[1]) >= 0 {
				if kept := r.take(2)[1:]; kept != "\n" {
					r.write(kept)
				}
				continue
			}
			r.write(r.take(1))
		default:
			r.write(r.take(1))
		}
	}
	r.lost = true
}

// escape reads a backslash and what it makes plain.
func (r *reader) escape() {
	if len(r.rest) < 2 {
		r.lost = true
		return
	}
	if kept := r.take(2)[1:]; kept != "\n" {
		r.quoted = true
		r.write(kept)
	}
}

// named reports whether b may be in a variable's name, and first whether it
// may begin one.
func named(b byte, first bool) bool {
	return b == '_' || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' ||
		!first && '0' <= b && b <= '9'
}

// name is the length of the variable's name s begins with.
func name(s string) int {
	n := 0
	for n < len(s) && named(s[n], n == 0) {
		n++
	}
	return n
}

// expand reads a dollar, in double quotes or bare.
func (r *reader) expand(held bool) {
	r.take(1)
	braced := strings.HasPrefix(r.rest, "{")
	if braced {
		r.take(1)
	}
	n := name(r.rest)
	if n == 0 {
		// A dollar that begins nothing is a dollar.
		alone := r.rest == "" || strings.ContainsRune(" \t\r\n/;|&",
			rune(r.rest[0])) || held && r.rest[0] == '"'
		if braced || !alone {
			r.lost = true
			return
		}
		r.write("$")
		return
	}
	value, known := r.set[r.take(n)]
	if braced && !strings.HasPrefix(r.rest, "}") || !known ||
		// Bare, a value with spaces or a pattern is not one word.
		!held && strings.ContainsAny(value, " \t\n*?[") {
		r.lost = true
		return
	}
	if braced {
		r.take(1)
	}
	if len(r.words) == 0 && !r.assigning() {
		r.given = true
	}
	r.quoted = true
	r.write(value)
}

// assigning reports whether the word being read begins an assignment.
func (r *reader) assigning() bool {
	word := r.word.String()[:r.plain]
	n := name(word)
	return n > 0 && n < len(word) && word[n] == '='
}

// drop forgets the word being read.
func (r *reader) drop() {
	r.word.Reset()
	r.begun, r.quoted, r.plain = false, false, 0
}

// finish ends the word being read, if there is one.
func (r *reader) finish() {
	if !r.begun {
		return
	}
	word := r.word.String()
	if len(r.words) == 0 && r.assigning() {
		key, value, _ := strings.Cut(word, "=")
		r.assigned = append(r.assigned, [2]string{key, value})
	} else {
		r.words = append(r.words, word)
	}
	r.drop()
}

// end ends the command being read, and notes what follows it.
func (r *reader) end(then string) {
	r.finish()
	piped := r.joined == "|"
	switch {
	case len(r.words) > 0:
		r.lost = r.lost || r.given
		r.all = append(r.all, Command{Words: r.words, Piped: piped})
	case len(r.assigned) > 0:
		// One in a pipe is forgotten with it, and one after || may
		// not be made.
		if piped || then == "|" || r.joined == "||" {
			r.lost = true
		}
		for _, a := range r.assigned {
			r.set[a[0]] = a[1]
		}
	case then == ";" && r.joined != ";" && r.joined != "":
		// Something was to follow, and nothing did.
		r.lost = true
	}
	r.words, r.assigned, r.given = nil, nil, false
	r.joined = then
}
