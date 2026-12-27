// Package answer joins what an agent may ask, which is package tool's, to
// the server that holds karl, which knows nothing of what is asked.
//
// A request is read strictly: a field that is not the tool's is refused by
// name, so that a misspelled one is not quietly left out.
//
// When karl is behind in a way that bears on the answer, one short line
// says so, within the answer's ceiling. Sources that failed for good are no
// such way, since they would put that line on every answer. karl's status
// has them.
package answer

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/tool"
)

const (
	// quoteLeast is the least of a quoted snippet that is left.
	quoteLeast = 20
	// more marks a snippet that was cut.
	more = "…"
)

// Answerer answers requests, showing times where Zone says and calling the
// person Person, when that is told.
type Answerer struct {
	Zone   *time.Location
	Person string
	// Desk keeps two readers of one name from being given the same mail.
	Desk *tool.Desk
}

// Answer reads a request and answers it, or says why it is refused.
func (a Answerer) Answer(
	ctx context.Context, karl serve.Karl, request []byte, as serve.Currency,
) (serve.Given, error) {
	asked, err := Read(request)
	if err != nil {
		return serve.Given{}, err
	}
	from := tool.Karl{Recall: karl, Store: karl, Zone: a.Zone,
		Person: a.Person, Desk: a.Desk}
	text, receipt := tool.Give(ctx, from, asked)
	// What was said before karl last had everything, it has.
	if as.Cause == serve.Waiting && asked.Before(as.Current, a.Zone) {
		return serve.Given{Text: text, Receipt: receipt}, nil
	}
	text = behind(asked, text, lag(as, a.Zone))
	return serve.Given{Text: text, Receipt: receipt}, nil
}

// Received counts what came with a receipt as given.
func (a Answerer) Received(
	ctx context.Context, karl serve.Karl, receipt string,
) error {
	return tool.Received(ctx, tool.Karl{Store: karl, Desk: a.Desk}, receipt)
}

// fields are the names a request may use, as tool declares them.
func fields() []string {
	var names []string
	for field := range reflect.TypeFor[tool.Request]().Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		names = append(names, name)
	}
	return names
}

// Read reads a request, which is one JSON object of the tool's fields and
// nothing else.
func Read(request []byte) (tool.Request, error) {
	var asked tool.Request
	var given map[string]json.RawMessage
	err := json.Unmarshal(request, &given)
	if err != nil || given == nil {
		return asked, errors.New("the request is not one JSON object")
	}
	known := fields()
	for name := range given {
		if !slices.Contains(known, name) {
			const unknown = "unknown field %.40q: the fields are %s"
			list := strings.Join(known, ", ")
			return asked, fmt.Errorf(unknown, name, list)
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(request))
	var wrong *json.UnmarshalTypeError
	if err := decoder.Decode(&asked); errors.As(err, &wrong) {
		const mistyped = "the field %q cannot be a %s"
		return asked, fmt.Errorf(mistyped, wrong.Field, wrong.Value)
	} else if err != nil {
		return asked, fmt.Errorf("the request cannot be read: %w", err)
	}
	return asked, nil
}

// lag is the line for what holds karl back, or empty when that does not
// bear on an answer.
func lag(as serve.Currency, zone *time.Location) string {
	switch as.Cause {
	case serve.Loading:
		return "karl is still loading; this may be incomplete"
	case serve.Waiting:
		// These are the conversations going on now, as a rule.
		const upTo = "karl has read all up to %s; %s"
		newer := "1 session has newer lines"
		if as.Waiting != 1 {
			newer = fmt.Sprintf("%d sessions have newer lines",
				as.Waiting)
		}
		at := as.Current.In(cmp.Or(zone, time.UTC))
		return fmt.Sprintf(upTo, at.Format("2006-01-02 15:04"), newer)
	case serve.Disk:
		return "karl is behind: the disk is nearly full"
	case serve.Index:
		return "karl is behind: its index is not up to date"
	}
	return ""
}

// behind puts the line on an answer, when there is one to put. A pull that
// gave events has what was asked for, however far behind karl is.
func behind(asked tool.Request, text, line string) string {
	pulled := asked.Pull != "" && strings.Contains(text, "\n")
	if line == "" || pulled {
		return text
	}
	cut, fits := trim(text, asked.Most()-len("\n")-len(line))
	if !fits {
		return text
	}
	return cut + "\n" + line
}

// trim shortens the longest quoted snippets until text takes no more than
// room, so that no line, cite or date is lost. It says whether it could.
func trim(text string, room int) (string, bool) {
	lines := strings.Split(text, "\n")
	for over := len(text) - room; over > 0; {
		at, from, to := longest(lines)
		if at < 0 {
			return text, false
		}
		words := lines[at][from:to]
		keep := max(len(words)-over-len(more), quoteLeast)
		for keep > 0 && !utf8.RuneStart(words[keep]) {
			keep--
		}
		line := lines[at]
		lines[at] = line[:from] + words[:keep] + more + line[to:]
		over -= len(words) - keep - len(more)
	}
	return strings.Join(lines, "\n"), true
}

// longest finds the longest quoted snippet that can still be shortened: its
// line, or -1, and where its words begin and end.
func longest(lines []string) (at, from, to int) {
	at, most := -1, quoteLeast+len(more)+utf8.UTFMax
	for i, line := range lines {
		start := strings.Index(line, "«")
		end := strings.LastIndex(line, "»")
		if start < 0 || end < 0 {
			continue
		}
		start += len("«")
		if end-start > most {
			at, from, to, most = i, start, end, end-start
		}
	}
	return at, from, to
}
