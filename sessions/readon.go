package sessions

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

const (
	// readOnFrom is the size from which a transcript is read on. A smaller
	// one is read whole in tens of milliseconds, and leaves no index.
	readOnFrom = 4 << 20
	// ReadOnWithin is how lately a transcript must have been written to
	// be read on. An older one is taken for finished, and keeps no index.
	ReadOnWithin = 7 * 24 * time.Hour
	// tailSize is how much before the place reached must be unchanged.
	tailSize = 4 << 10
	// indexBatch is how many lines are held before the index takes them.
	indexBatch = 4096
)

// onward is one read of a transcript that goes on from a saved state.
type onward struct {
	reading
	// index holds the lines of this copy.
	index stream.Index
	// from is where the last read stopped, the zero value when this one
	// starts at the beginning.
	from saved
	// size is the file's when the read began. No further is read.
	size int64
	// pieces are the earlier lines vulture is handed again.
	pieces []piece
	// marks follow the new lines as they pass.
	marks marks
	to    *chooser
	// split counts the new whole lines, of which there are complete.
	split    splitter
	complete int64
	// read are the new lines vulture has been handed and not yet said what
	// it made of.
	read []passing
	// lines are those the index has not been given.
	lines []stream.Line
	// chosen is the chooser as the whole lines left it.
	chosen *keptChooser
	// state is what to read on from next time.
	state []byte
}

// readOn begins a read that goes on from a state, or starts again when the
// state is missing, of another revision, or no longer fits the file.
func (asked reading) readOn(ctx context.Context, state []byte,
	index stream.Index) (stream.Reading, error) {
	asked.books = &books{}
	run := &onward{reading: asked, index: index,
		to: newChooser(asked.platform, asked.session.GetId())}
	err := run.resume(ctx, state)
	if errors.Is(err, errStale) {
		run.from, run.pieces, err = saved{}, nil, nil
	}
	if err != nil {
		return stream.Reading{}, fmt.Errorf("sessions: %s: %w",
			asked.session.GetPath(), err)
	}
	run.marks = run.from.marksFor(run.platform)
	run.to.restore(run.from.Chooser)
	return stream.Reading{Again: run.from.Offset == 0, Items: run.items,
		Reached: run.reached, Account: run.account,
		Modified: asked.session.GetModified().AsTime()}, nil
}

// resume takes up a saved state and chooses the lines to hand again. It
// gives errStale when the read must start at the beginning.
func (run *onward) resume(ctx context.Context, state []byte) error {
	file, err := os.Open(run.session.GetPath())
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	run.size = info.Size()
	if err := run.fits(file, state); err != nil {
		return err
	}
	want, err := run.ask(file)
	if err != nil {
		return err
	}
	was := run.from.marksFor(run.platform)
	from := &finder{file: file, index: run.index, upto: run.from.Lines,
		refs: was.refs}
	run.pieces, err = was.lay(ctx, from, want)
	return err
}

// fits takes the state if the file still begins with what it covers, as
// far as the stretch before the place reached can tell.
func (run *onward) fits(file io.ReaderAt, state []byte) error {
	var was saved
	if json.Unmarshal(state, &was) != nil ||
		was.Revision != readOnRevision || was.Offset > run.size {
		return errStale
	}
	tail, err := tailOf(file, was.Offset)
	if err != nil || !bytes.Equal(tail, was.Tail) {
		return errors.Join(err, errStale)
	}
	run.from = was
	return nil
}

// tailOf is the hash of the stretch that ends at off.
func tailOf(file io.ReaderAt, off int64) ([]byte, error) {
	start := max(off-tailSize, 0)
	hash := sha256.New()
	_, err := io.Copy(hash, io.NewSectionReader(file, start, off-start))
	return hash.Sum(nil), err
}

// added is the part of the file not yet read.
func (run *onward) added(file io.ReaderAt) io.Reader {
	return io.NewSectionReader(file, run.from.Offset,
		run.size-run.from.Offset)
}

// ask reads the new part once for what it looks up, before vulture does.
func (run *onward) ask(file io.ReaderAt) (*wanted, error) {
	want := &wanted{refs: map[int64]bool{}, stamps: map[int64]bool{}}
	ask := run.from.marksFor(run.platform)
	split := &splitter{from: run.added(file),
		each: func(_, _ int64, line []byte) { ask.ask(want, line) }}
	// A torn last line is asked of too, since it is read.
	_, err := io.Copy(io.Discard, split)
	ask.ask(want, split.held)
	return want, err
}

// passing is a new whole line on its way through vulture.
type passing struct {
	at   spot
	line []byte
}

// passed takes each new whole line as vulture's reading goes by it, which
// is ahead of what vulture has made of it.
func (run *onward) passed(off, length int64, line []byte) {
	run.complete++
	run.books.now.passed(line)
	at := spot{Line: run.from.Lines + run.complete, Offset: off,
		Length: length}
	// A long line's bytes are not used again, and are not copied.
	if cap(line) <= keptCap {
		line = bytes.Clone(line)
	}
	run.read = append(run.read, passing{at: at, line: line})
}

// keep follows the next new line, now that vulture has said what it made
// of it. One it would not read is no more to karl than a place.
func (run *onward) keep(seen vulture.Seen) {
	if len(run.read) == 0 {
		return
	}
	next := run.read[0]
	run.read = run.read[1:]
	if slices.ContainsFunc(seen.Events(), overCap) {
		next.line = nil
	}
	for _, under := range run.marks.keep(next.at, next.line) {
		run.lines = append(run.lines, stream.Line{Ref: under,
			Number: next.at.Line, Offset: next.at.Offset,
			Length: next.at.Length})
	}
}

// overCap reports whether an event says its line was too long to read.
func overCap(of *vulturev1.Event) bool {
	return of.GetFinding().GetKind() ==
		vulturev1.FindingKind_FINDING_KIND_OVER_CAP
}

// items yields what the new lines give, or the error that stops the read.
func (run *onward) items(yield func(stream.Item, error) bool) {
	if err := run.scan(context.Background(), yield); err != nil &&
		!errors.Is(err, errEnough) {
		yield(stream.Item{}, fmt.Errorf("sessions: %s: %w",
			run.session.GetPath(), err))
	}
}

// errEnough says the caller wants no more items.
var errEnough = errors.New("sessions: enough")

// scan hands vulture the lines chosen and then the new ones.
func (run *onward) scan(ctx context.Context,
	yield func(stream.Item, error) bool) error {
	file, err := os.Open(run.session.GetPath())
	if err != nil {
		return err
	}
	defer file.Close()
	placed, err := run.described()
	if err != nil {
		return err
	}
	run.open()
	run.books.now.done = run.from.Lines
	for seen, err := range vulture.Scan(run.source(file),
		run.session.GetId()) {
		if err == nil {
			err = run.one(ctx, seen, placed, yield)
		}
		if err != nil {
			return err
		}
	}
	if err := run.finish(file); err != nil {
		return err
	}
	run.shut()
	return nil
}

// source is what vulture reads: the lines chosen, then the new part.
func (run *onward) source(file io.ReaderAt) io.Reader {
	var all []io.Reader
	for _, each := range run.pieces {
		all = append(all, each.reader(file))
	}
	run.split = splitter{from: run.added(file), off: run.from.Offset,
		each: run.passed}
	return io.MultiReader(append(all, &run.split)...)
}

// real is the line in the file of the line vulture counts as at.
func (run *onward) real(at int64) int64 {
	again := int64(len(run.pieces))
	if at <= again {
		return run.pieces[at-1].at.Line
	}
	return run.from.Lines + at - again
}

// one gives the items of one line. What the lines handed again give was
// given when they were new.
func (run *onward) one(ctx context.Context, seen vulture.Seen,
	placed *vulturev1.Event, yield func(stream.Item, error) bool) error {
	at, again := seen.Line(), int64(len(run.pieces))
	if at != 0 && at <= again {
		return nil
	}
	// A torn line, and what vulture owes at the end, are given but not
	// remembered: the next read meets them again.
	if at == 0 || at-again > run.complete {
		run.choose()
	} else {
		run.keep(seen)
	}
	for _, of := range seen.Events() {
		if err := run.give(of, placed, yield); err != nil {
			return err
		}
	}
	if queued := seen.Queued(); queued != nil {
		items := run.to.queued(queued, run.real(at))
		run.books.now.gave(items)
		if err := give(items, yield); err != nil {
			return err
		}
	}
	return run.flush(ctx, indexBatch)
}

// give puts one event's lines right and hands on its items.
func (run *onward) give(of, placed *vulturev1.Event,
	yield func(stream.Item, error) bool) error {
	switch {
	case placed != nil && of.GetRecord().HasAbout():
		of = placed
	case len(run.pieces) > 0:
		of = renumbered(of, run.real)
	}
	run.tell(of.GetFinding())
	items := run.to.take(fed{of: of})
	run.books.now.saw(of, items)
	return give(items, yield)
}

// give yields items until the caller has had enough.
func give(items []stream.Item,
	yield func(stream.Item, error) bool) error {
	for _, item := range items {
		if !yield(item, nil) {
			return errEnough
		}
	}
	return nil
}

// flush gives the index the lines held, once there are over a number.
func (run *onward) flush(ctx context.Context, over int) error {
	if len(run.lines) <= over {
		return nil
	}
	err := run.index.Add(ctx, run.lines)
	run.lines = run.lines[:0]
	return err
}

// choose notes the chooser as the whole lines left it, once.
func (run *onward) choose() {
	if run.chosen == nil {
		chosen := run.to.kept()
		run.chosen = &chosen
	}
}

// finish makes the state to read on from. There is none for a file with
// no whole line, or one that cannot be read on.
func (run *onward) finish(file io.ReaderAt) error {
	run.choose()
	now := saved{Revision: readOnRevision, Offset: run.split.off,
		Lines: run.from.Lines + run.complete}
	switch of := run.marks.(type) {
	case *claudeMarks:
		now.Claude = of
	case *codexMarks:
		now.Codex = of
	}
	if now.Lines == 0 || !run.marks.resumes() {
		return nil
	}
	now.Chooser = *run.chosen
	tail, err := tailOf(file, now.Offset)
	if err != nil {
		return err
	}
	now.Tail = tail
	if err := sumAll(run.marks, file); err != nil {
		return err
	}
	run.state, err = json.Marshal(now)
	return err
}

// reached is what the read got to.
func (run *onward) reached() ([]byte, []stream.Line) {
	if run.state == nil {
		return nil, nil
	}
	return run.state, run.lines
}
