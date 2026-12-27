// Package sentinel says at once when something is wrong with what karl has
// taken in: units it cannot account for, events it was given and does not
// hold, and what is new in a harness's files. It speaks in counts and type
// names, never in what was said.
package sentinel

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/stream"
)

// The marks sentinel keeps: each type a harness has been seen to write,
// each found new since, and that a first whole pass has set the baseline.
const (
	seenPrefix = "seen:"
	newPrefix  = "new:"
	baseline   = "seen.baseline"
)

// overCapWord and jumpWord are what a config says is known besides types.
const (
	overCapWord = stream.UnitOverCap
	jumpWord    = "jump:"
)

// A share has jumped when a harness version's is over twice the others'
// and two in a hundred more, over at least twenty units.
const (
	jumpLeast = 20
	jumpTimes = 2
	jumpOver  = 0.02
)

// Report is what there is to say.
type Report struct {
	// Faults are what does not add up: a unit not accounted for, or an
	// event not held. Each is a fault of karl's or a source's.
	Faults []string `json:"faults,omitempty"`
	// Alarms are accounted for and lost, and not yet known to the
	// person: unknown types, lines over the cap, and jumps.
	Alarms []string `json:"alarms,omitempty"`
	// News are types first seen since karl's first whole pass.
	News []string `json:"news,omitempty"`
	// Losses count, by harness and type, what is accounted for and whose
	// contents are not kept.
	Losses []string `json:"losses,omitempty"`
}

// Tripped reports whether anything here makes karl unwell.
func (r Report) Tripped() bool { return len(r.Faults)+len(r.Alarms) > 0 }

// Marks is what sentinel needs of a store, which *store.Store has.
type Marks interface {
	Marked(ctx context.Context, prefix string) (map[string]string, error)
	SetMark(ctx context.Context, source, mark string) error
}

// Look reads every account and says what there is to say. known holds
// "harness word" for each the config says the person knows of.
//
// Whole says karl has just been through everything once, which the first
// time takes what it has seen for the baseline.
func Look(ctx context.Context, marks Marks, known map[string]bool,
	whole bool) (Report, []string, error) {
	held, err := marks.Marked(ctx, collect.AccountPrefix)
	if err != nil {
		return Report{}, nil, err
	}
	all := gathered(held)
	report := Report{Faults: all.faults, Alarms: all.alarms(known),
		Losses: all.losses()}
	first, err := met(ctx, marks, all, known, whole)
	if err != nil {
		return Report{}, nil, err
	}
	report.News, err = news(ctx, marks, known)
	return report, first, err
}

// unread is the fault of an account that is no account.
const unread = "an account cannot be read"

// tally is every account taken together.
type tally struct {
	faults []string
	// loss counts by harness and "what type".
	loss map[string]int64
	// types holds each harness's types, and the version first met.
	types map[string]string
	// units and of count by harness and version, and by disposition.
	units map[version]int64
	of    map[version]map[string]int64
}

// version is one release of a harness.
type version struct{ harness, number string }

// gathered takes the accounts together.
func gathered(held map[string]string) *tally {
	all := &tally{loss: map[string]int64{}, types: map[string]string{},
		units: map[version]int64{}, of: map[version]map[string]int64{}}
	for _, name := range slices.Sorted(maps.Keys(held)) {
		var account stream.Account
		if json.Unmarshal([]byte(held[name]), &account) != nil {
			all.faults = append(all.faults, unread)
			continue
		}
		all.take(name, account)
	}
	return all
}

// take adds one account.
func (all *tally) take(name string, a stream.Account) {
	for _, fault := range a.Faults() {
		all.faults = append(all.faults, fmt.Sprintf("%s %s: %s "+
			"(units %d, given %d, held %d)", a.Harness, where(name),
			fault, a.Units, a.Given, a.Held))
	}
	for what, n := range a.Loss {
		all.loss[a.Harness+" "+what] += n
	}
	for kind := range a.Types {
		all.types[a.Harness+" "+kind] = a.Version
	}
	of := version{a.Harness, a.Version}
	all.units[of] += a.Units
	if all.of[of] == nil {
		all.of[of] = map[string]int64{}
	}
	for what, n := range a.Of {
		all.of[of][what] += n
	}
}

// where names a copy from its account's mark: its file, or its session's
// key for one that is no file. The mark gives the length of the key.
func where(name string) string {
	_, rest, _ := strings.Cut(strings.TrimPrefix(name,
		collect.AccountPrefix), ":")
	size, rest, _ := strings.Cut(rest, ":")
	n, err := strconv.Atoi(size)
	if err != nil || n < 0 || n >= len(rest) {
		return rest
	}
	return rest[n:]
}

// alarms are the losses that are not yet known.
func (all *tally) alarms(known map[string]bool) []string {
	var made []string
	for _, key := range stream.Keys(all.loss) {
		if said, ok := all.alarm(key, known); ok {
			made = append(made, said)
		}
	}
	return append(made, all.jumps(known)...)
}

// alarm says of one loss what alarms about it, if anything does.
func (all *tally) alarm(key string, known map[string]bool) (string, bool) {
	harness, rest, _ := strings.Cut(key, " ")
	what, kind, _ := strings.Cut(rest, " ")
	var of string
	switch {
	case what == stream.UnitUnknown && !known[harness+" "+kind]:
		of = "of unknown type"
	case what == stream.UnitOverCap && !known[harness+" "+overCapWord]:
		of = "over the line cap"
	default:
		return "", false
	}
	n := all.loss[key]
	return fmt.Sprintf("%s: %d %s %s", harness, n, of, kind), true
}

// losses are the known losses, counted by harness and type.
func (all *tally) losses() []string {
	var made []string
	for _, key := range stream.Keys(all.loss) {
		made = append(made, fmt.Sprintf("%s: %d", key, all.loss[key]))
	}
	return made
}

// watched are the dispositions whose share of a version's units is watched.
var watched = []string{stream.UnitUnknown, stream.UnitOverCap,
	stream.UnitMalformed}

// jumps are the versions of a harness in which a share of bad units is far
// over that of its other versions.
func (all *tally) jumps(known map[string]bool) []string {
	var made []string
	for of := range all.units {
		made = append(made, all.jumped(of, known)...)
	}
	slices.Sort(made)
	return made
}

// jumped are the kinds of one version that have jumped.
func (all *tally) jumped(of version, known map[string]bool) []string {
	var made []string
	for _, what := range watched {
		here, elsewhere, n := all.share(of, what)
		over := n >= jumpLeast && here > jumpTimes*elsewhere+jumpOver
		if !over || known[of.harness+" "+jumpWord+what] {
			continue
		}
		const said = "%s %s: %s is %.1f%% of units, " +
			"%.1f%% in other versions"
		made = append(made, fmt.Sprintf(said, of.harness, of.number,
			what, 100*here, 100*elsewhere))
	}
	return made
}

// share is a version's share of units of a kind, the share in its
// harness's other versions, and how many it has. A harness with one
// version has no other to differ from.
func (all *tally) share(of version, what string) (
	here, elsewhere float64, n int64) {
	var units, count int64
	for other, total := range all.units {
		if other.harness == of.harness && other != of {
			units, count = units+total, count+all.of[other][what]
		}
	}
	n = all.of[of][what]
	if units == 0 || all.units[of] == 0 {
		return 0, 0, 0
	}
	return float64(n) / float64(all.units[of]),
		float64(count) / float64(units), n
}

// met records the types not seen before, and returns those that are new,
// to be said once. Before the baseline nothing is new.
func met(ctx context.Context, marks Marks, all *tally,
	known map[string]bool, whole bool) ([]string, error) {
	seen, err := marks.Marked(ctx, seenPrefix)
	if err != nil {
		return nil, err
	}
	based, err := marks.Marked(ctx, baseline)
	if err != nil {
		return nil, err
	}
	var first []string
	for _, key := range slices.Sorted(maps.Keys(all.types)) {
		if _, ok := seen[seenPrefix+key]; ok {
			continue
		}
		number := all.types[key]
		if len(based) > 0 && !known[key] {
			err = marks.SetMark(ctx, newPrefix+key, number)
			first = append(first, key+" "+number)
		}
		if err == nil {
			err = marks.SetMark(ctx, seenPrefix+key, number)
		}
		if err != nil {
			return nil, err
		}
	}
	if whole && len(based) == 0 {
		err = marks.SetMark(ctx, baseline, "1")
	}
	return first, err
}

// news are the types found new that the config does not yet know.
func news(ctx context.Context, marks Marks,
	known map[string]bool) ([]string, error) {
	held, err := marks.Marked(ctx, newPrefix)
	if err != nil {
		return nil, err
	}
	var made []string
	for _, name := range slices.Sorted(maps.Keys(held)) {
		key := strings.TrimPrefix(name, newPrefix)
		if !known[key] {
			with := key + " " + held[name]
			made = append(made, strings.TrimSpace(with))
		}
	}
	return made, nil
}

// Concerns says what of a report bears on an answer, to be added to it, or
// nothing. The words are yet to be written.
func Concerns(_ Report, _ string) string { return "" }
