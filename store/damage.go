package store

// A read that meets damage still gives what it could, with an error that
// names the rest, so that one bad block does not stop a reader for good.

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
)

// Damage is the error of a read that met events it could not give. What
// could be read comes with it. errors.Is matches it to ErrDamaged, and
// errors.As finds it.
type Damage struct {
	// IDs are the events that could not be read.
	IDs []int64
	// first is what was wrong with the first of them.
	first error
	// seen holds the IDs, so that each is listed once.
	seen map[int64]bool
}

// Error says what was wrong with the first, and how many more there are.
func (d *Damage) Error() string {
	if len(d.IDs) > 1 {
		return fmt.Sprintf("%v, and %d more", d.Unwrap(), len(d.IDs)-1)
	}
	return d.Unwrap().Error()
}

// Unwrap gives what was wrong with the first. A Damage made by others,
// with only its IDs, is damage all the same.
func (d *Damage) Unwrap() error {
	return cmp.Or(d.first, ErrDamaged)
}

// add notes one event that could not be read.
func (d *Damage) add(id int64, why error) {
	if d.seen[id] {
		return
	}
	if d.seen == nil {
		d.seen, d.first = map[int64]bool{}, why
	}
	d.seen[id], d.IDs = true, append(d.IDs, id)
}

// sound drops the events that are damaged.
func (d *Damage) sound(got []Stored) []Stored {
	lost := func(s Stored) bool { return d.seen[s.ID] }
	return slices.DeleteFunc(got, lost)
}

// partial reports whether an error leaves what was read usable.
func partial(err error) bool {
	var d *Damage
	return errors.As(err, &d)
}

// outcome is what a read of many events returns: nothing with any error but
// damage, and with that the events that could be read.
func outcome(op string, got []Stored, err error) ([]Stored, error) {
	if err == nil {
		return got, nil
	}
	if !partial(err) {
		got = nil
	}
	return got, fmt.Errorf("store: %s: %w", op, err)
}
