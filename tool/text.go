package tool

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/the-vorrh/karl/store"
)

// citeHex is how many hex digits of a ref a short cite keeps. Among ten
// million events, one meets another by chance once in thirty million.
const citeHex = 12

// ellipsis marks where something was shortened.
const ellipsis = "…"

// escapes are terminal control sequences, which old transcripts hold.
var escapes = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]` +
	`|\x1b\][^\x07\x1b]*(\x07|\x1b\\)?` +
	`|\x1b[PX^_][^\x1b]*(\x1b\\)?` +
	`|\x1b[ -/]*[0-~]?`)

// breaks turns every way of ending a line into one, so each gets a mark.
var breaks = strings.NewReplacer("\r\n", "\n", "\r", "\n",
	"\u0085", "\n", "\u2028", "\n", "\u2029", "\n", "\t", "  ")

// unquoting keeps recalled words from closing their own quotation.
var unquoting = strings.NewReplacer("«", "<<", "»", ">>")

// short is the cite of an event: the start of its ref.
func short(s store.Stored) string {
	return "#" + s.Ref[:min(len(s.Ref), citeHex)]
}

// clean makes recalled words safe to show, keeping their lines. Nothing is
// left out but what would steer a terminal or reorder a line.
func clean(text string) string {
	text = strings.ToValidUTF8(text, "�")
	text = escapes.ReplaceAllString(text, "")
	// A replacer copies even a text it changes nothing of.
	if strings.ContainsAny(text, "\r\t\u0085\u2028\u2029") {
		text = breaks.Replace(text)
	}
	return strings.Map(visible, text)
}

// visible turns controls and marks of direction into spaces. The joiner
// that holds some emoji together stays.
func visible(r rune) rune {
	const joiner = '\u200d'
	if r == '\n' {
		return r
	}
	if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) && r != joiner {
		return ' '
	}
	return r
}

// label makes a name or other stray word fit on a line of karl's, in at
// most limit bytes, unable to look like a quotation.
func label(text string, limit int) string {
	text = unquoting.Replace(clean(text))
	text = strings.Join(strings.Fields(text), " ")
	if len(text) <= limit {
		return text
	}
	return text[:boundary(text, limit-len(ellipsis))] + ellipsis
}

// boundary is the last start of a character at or before at.
func boundary(text string, at int) int {
	at = max(min(at, len(text)), 0)
	for at > 0 && at < len(text) && !utf8.RuneStart(text[at]) {
		at--
	}
	return at
}

// take fills at most room bytes with marked lines from the front of a
// clean text, and says how many bytes of it they hold. Lines are kept
// whole unless one could never fit.
func take(text string, room int) (string, int) {
	var out strings.Builder
	used := 0
	for used < len(text) {
		line, _, ended := strings.Cut(text[used:], "\n")
		if out.Len()+len(line)+3 <= room {
			out.WriteString("| " + line + "\n")
			used += len(line)
			if ended {
				used++
			}
			continue
		}
		if out.Len() == 0 || len(line)+3 > room {
			part := line[:boundary(line, room-out.Len()-3)]
			if part != "" {
				out.WriteString("| " + part + "\n")
				used += len(part)
			}
		}
		break
	}
	return out.String(), used
}

// date is when, to the minute, where the question is asked.
func (q *question) date(at time.Time) string {
	if at.IsZero() {
		return "undated"
	}
	return at.In(q.zone).Format("2006-01-02 15:04")
}

// quoted writes a string as JSON, with anything unprintable escaped, so
// that an agent can send it back exactly.
func quoted(text string) string {
	encoded, err := json.Marshal(text)
	if err != nil {
		return `""`
	}
	var out strings.Builder
	for _, r := range string(encoded) {
		if visible(r) == r && r != '\u2028' && r != '\u2029' {
			out.WriteRune(r)
			continue
		}
		for _, unit := range utf16.Encode([]rune{r}) {
			fmt.Fprintf(&out, `\u%04x`, unit)
		}
	}
	return out.String()
}

// day is the date alone, or that there is none.
func (q *question) day(at time.Time) string {
	date, _, _ := strings.Cut(q.date(at), " ")
	return date
}
