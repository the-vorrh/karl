package main

// karl export writes what karl holds as a ChatGPT export. It reads the
// database itself, so it needs no karl running, and is not held to the
// size of an answer over the socket.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/the-vorrh/karl/export"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/puzzlemouth/pzm"
	"github.com/the-vorrh/puzzlemouth/share"
)

// opener opens the store at a url, and returns what closes it.
type opener func(context.Context, string) (export.Store, func(), error)

// openStore opens karl's database.
func openStore(
	ctx context.Context, url string,
) (export.Store, func(), error) {
	s, err := store.Open(ctx, url)
	if err != nil {
		return nil, nil, err
	}
	return s, s.Close, nil
}

// days are the ways --from and --to may be written, and how long each
// names, so that --to takes in the whole of it.
var days = []struct {
	form                string
	years, months, days int
}{
	{time.RFC3339, 0, 0, 0}, {"2006-01-02T15:04", 0, 0, 0},
	{"2006-01-02", 0, 0, 1}, {"2006-01", 0, 1, 0}, {"2006", 1, 0, 0},
}

// moment reads a time, as the start of what it names or, as an end, the
// start of what follows.
func moment(name, text string, end bool) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	for _, d := range days {
		at, err := time.ParseInLocation(d.form, text, time.Local)
		if err != nil {
			continue
		}
		if end {
			at = at.AddDate(d.years, d.months, d.days)
		}
		return at, nil
	}
	const bad = "--%s %q: use 2024-03-05, 2024-03, 2024 or " +
		"2024-03-05T14:00"
	return time.Time{}, fmt.Errorf(bad, name, text)
}

// picked is what a call of export asks for.
func picked(call pzm.Call) (export.Pick, error) {
	from, one := moment("from", call.Value("from"), false)
	to, two := moment("to", call.Value("to"), true)
	return export.Pick{Names: call.List("of"),
		Sessions: call.List("session"), From: from, To: to,
		Subs: call.On("all")}, errors.Join(one, two)
}

// target is where an export goes: a new file, standard output, or for a
// dry run nowhere. done is called with what became of it.
func target(call pzm.Call) (io.Writer, func(error) error, error) {
	into := call.Value("into")
	keep := func(err error) error { return err }
	switch {
	case call.DryRun():
		return io.Discard, keep, nil
	case into == "":
		return call.Out(), keep, nil
	}
	// #nosec G304 -- the person names the file, which must be new
	file, err := os.OpenFile(into, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("--into makes a new file: %w", err)
	}
	return file, func(err error) error {
		err = errors.Join(err, file.Close())
		if err != nil {
			// Cut short it is no export, and it is ours to remove.
			err = errors.Join(err, os.Remove(into))
		}
		return err
	}, nil
}

// export is karl export.
func (v verbs) export(call pzm.Call) error {
	url := v.get(call).Database
	if url == "" {
		return errors.New("set database in " + file)
	}
	pick, err := picked(call)
	if err != nil {
		return err
	}
	ctx := context.Background()
	held, done, err := v.open(ctx, url)
	if err != nil {
		return err
	}
	defer done()
	out, finish, err := target(call)
	if err != nil {
		return err
	}
	paced, refused := pace(call.Share())
	counts, err := export.Write(ctx, out, held, pick, paced)
	if err := finish(errors.Join(err, *refused)); err != nil {
		return err
	}
	return v.tally(call, counts)
}

// tally says what was written and what could not be. With the export on
// standard output it goes to the error stream, which pzm gives no verb.
func (v verbs) tally(call pzm.Call, counts export.Counts) error {
	to := v.errs
	if call.DryRun() || call.Value("into") != "" {
		to = call.Out()
	}
	text := counts.String()
	if call.DryRun() {
		text = "would write " + text
	}
	_, err := io.WriteString(to, text)
	return err
}

// pace holds the work to its share of a core, a session at a time, and
// says what the idler refused, if anything.
func pace(s share.Share) (func(), *error) {
	idler := s.Idler()
	refused := idler.Begin()
	return func() {
		err := idler.Idle(context.Background())
		refused = errors.Join(refused, err, idler.Begin())
	}, &refused
}
