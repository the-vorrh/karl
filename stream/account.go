package stream

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
)

// What can become of a unit of a source: a line, a row or a message.
const (
	// UnitKept units gave at least one item.
	UnitKept = "kept"
	// UnitLeft ones gave events, all of which karl leaves out.
	UnitLeft = "left"
	// UnitBare ones gave only a record: vulture's rules skip them.
	UnitBare = "bare"
	// UnitUnknown ones are of a type vulture does not know.
	UnitUnknown = "unknown"
	// UnitOverCap ones are longer than vulture reads.
	UnitOverCap = "over-cap"
	// UnitMalformed ones could not be parsed.
	UnitMalformed = "malformed"
	// UnitBlank ones have nothing in them.
	UnitBlank = "blank"
	// UnitUnaccounted ones are a fault: nothing was said of them.
	UnitUnaccounted = "unaccounted"
)

// Media counts results whose media karl replaced by its type and size.
const Media = "media"

// Account is what became of the units of one copy of a source, in counts
// and type names only.
type Account struct {
	// Harness is whose source it is.
	Harness string `json:"harness,omitempty"`
	// Units is how many there are, as karl counted them itself.
	Units int64 `json:"units"`
	// Of counts them by what became of them.
	Of map[string]int64 `json:"of,omitempty"`
	// Loss counts what is accounted for and not kept, by what became of
	// it and its type.
	Loss map[string]int64 `json:"loss,omitempty"`
	// Types counts units by the type the harness gave them.
	Types map[string]int64 `json:"types,omitempty"`
	// Given counts the events handed to the store, Held those of them it
	// holds for the session, and Added those that were new to it.
	Given int64 `json:"given"`
	Held  int64 `json:"held"`
	Added int64 `json:"added"`
	// Version is the harness's.
	Version string `json:"version,omitempty"`
	// Settling says the source was being written as it was counted, so
	// its count is not held to what was read.
	Settling bool `json:"settling,omitempty"`
}

// plain is what a type name may be made of. Anything else is not repeated,
// lest a source put its words where a name goes.
var plain = regexp.MustCompile(`^[A-Za-z0-9_./-]{0,60}$`)

// TypeName is a type as an account may give it.
func TypeName(said string) string {
	if plain.MatchString(said) {
		return said
	}
	return "(odd)"
}

// Untyped stands for the type of a unit that claims none.
const Untyped = "(untyped)"

// Count adds one unit's fate, with the type it claims. What karl did not
// keep of it, by vulture's choice or its own, is counted by both.
func (a *Account) Count(of, kind string) {
	a.Of = bump(a.Of, of, 1)
	if kind != "" {
		a.Types = bump(a.Types, kind, 1)
	}
	switch of {
	case UnitLeft, UnitBare, UnitUnknown, UnitOverCap, UnitMalformed:
		a.Loss = bump(a.Loss, of+" "+cmp.Or(kind, Untyped), 1)
	}
}

// Lose notes something of a kept unit that was not kept.
func (a *Account) Lose(what string) { a.Loss = bump(a.Loss, what, 1) }

// bump adds to a count, making the counts if there are none.
func bump(counts map[string]int64, key string,
	by int64) map[string]int64 {
	if counts == nil {
		counts = map[string]int64{}
	}
	counts[key] += by
	return counts
}

// Add takes in the account of a further part of the same copy.
func (a *Account) Add(of Account) {
	a.Units, a.Given = a.Units+of.Units, a.Given+of.Given
	a.Held, a.Added = a.Held+of.Held, a.Added+of.Added
	for into, from := range map[*map[string]int64]map[string]int64{
		&a.Of: of.Of, &a.Loss: of.Loss, &a.Types: of.Types} {
		for key, n := range from {
			*into = bump(*into, key, n)
		}
	}
	if of.Version != "" {
		a.Version = of.Version
	}
	if of.Harness != "" {
		a.Harness = of.Harness
	}
	a.Settling = of.Settling
}

// Faults are what does not add up, each in a few words. An account with
// none has every unit accounted for, and every event given held.
func (a Account) Faults() []string {
	var said int64
	for _, n := range a.Of {
		said += n
	}
	var all []string
	if a.Of[UnitUnaccounted] > 0 || !a.Settling && said != a.Units {
		all = append(all, "units not accounted for")
	}
	if a.Held < a.Given {
		all = append(all, "events given and not held")
	}
	if a.Added > a.Given {
		all = append(all, "more events stored than given")
	}
	return all
}

// Keys gives a map's keys in order.
func Keys(counts map[string]int64) []string {
	return slices.Sorted(maps.Keys(counts))
}
