// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"encoding/binary"
	"errors"
	"math"
	"path/filepath"
	"testing"

	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// TestANumberTooLargeIsNotCutToOneThatFits reads numbers that, cut to 32
// bits, would be one.
//
//	tests: reader.index, reader.below, reader.word
//	behaviour: what does not fit is damage, not the number it cuts down to
//	anti-test of: TestPathsSaved
//	ft:id=karl.recall.fits.read
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestANumberTooLargeIsNotCutToOneThatFits(t *testing.T) {
	t.Parallel()
	for what, read := range map[string]func(*reader){
		"index": func(r *reader) { r.index(5) },
		"below": func(r *reader) { r.below(5) },
		"word":  func(r *reader) { r.word() },
	} {
		r := &reader{rest: binary.AppendUvarint(nil, 1<<32+1)}
		if read(r); !r.bad {
			t.Error(what, "read it as one")
		}
	}
}

// TestASessionOrAListThatCannotBeIsRefused reads paths saved for a session
// there is not, and lists of ids whose steps do not lead where they say.
//
//	tests: decodePaths, idList.sound
//	behaviour: a session past those there are, or steps that lead elsewhere,
//	are refused
//	anti-test of: TestPathsSaved
//	ft:id=karl.recall.fits.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestASessionOrAListThatCannotBeIsRefused(t *testing.T) {
	t.Parallel()
	saved := moving().index().cur
	b := saved.paths.encode(nil)
	r := &reader{rest: b}
	if decodePaths(r, len(saved.sessions)-1); !r.bad {
		t.Error("paths of a session there is not were taken")
	}
	past := binary.AppendUvarint([]byte{1}, math.MaxInt64)
	for what, l := range map[string]idList{
		"another last": {steps: []byte{4}, last: 9},
		"cut short":    {steps: []byte{4, 0x80}, last: 4},
		"past the end": {steps: past, last: math.MinInt64},
	} {
		if l.sound() {
			t.Error(what, "was taken")
		}
	}
	whole := listed([]int64{1, 2, 900})
	if !whole.sound() {
		t.Error("a list as made was refused")
	}
}

// TestASegmentPointingAtNothingIsNotTaken opens segments whose documents
// point past the sessions, sets, tools or directories of the state.
//
//	tests: piece.fits
//	behaviour: a segment that points at nothing there is damaged
//	anti-test of: TestWhatIsKeptComesBackOrIsRefused
//	ft:id=karl.recall.fits.segment
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestASegmentPointingAtNothingIsNotTaken(t *testing.T) {
	t.Parallel()
	st := newState(0)
	st.number("claude:one")
	for what, c := range map[string]struct {
		note note
		by   caller
		fits bool
	}{
		"as they are": {note: note{session: 0}, fits: true},
		"of no one":   {note: note{session: -1}, fits: true},
		"a session":   {note: note{session: 1}},
		"a set":       {note: note{held: 1}},
		"a tool":      {by: caller{tool: 1}},
		"a directory": {by: caller{dir: 1}},
	} {
		w, err := segment.Create(filepath.Join(t.TempDir(), "s"),
			fieldsSize, unsynced)
		if err != nil {
			t.Fatal(err)
		}
		w.Doc(1, 1, fields(c.note, c.by))
		s, err := w.Finish()
		if err != nil {
			t.Fatal(err)
		}
		p, err := newPiece(s)
		if err != nil {
			t.Fatal(err)
		}
		err = p.fits(st)
		p.release()
		if (err == nil) != c.fits ||
			!c.fits && !errors.Is(err, segment.ErrDamaged) {
			t.Error(what, err)
		}
	}
}

// TestALargeNumberIsNotAnother notes a turn of a role and a kind past what
// a note has room for, and places past 32 bits.
//
//	tests: state.note, kind16, role8, held32
//	behaviour: a number past the room is kept as the last, and as no other
//	anti-test of: TestKinds
//	ft:id=karl.recall.fits.noted
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestALargeNumberIsNotAnother(t *testing.T) {
	t.Parallel()
	role, kind := vulturev1.Role(255), vulturev1.TurnKind(1<<16+1)
	turn := vulturev1.Turn_builder{Role: &role, Kind: &kind}
	event := vulturev1.Event_builder{Turn: turn.Build()}.Build()
	st := newState(0)
	st.note(store.Stored{ID: 1, Event: event})
	got := st.docs[1]
	if got.role != math.MaxInt8 || got.kind != math.MaxInt16 {
		t.Errorf("role %d, kind %d", got.role, got.kind)
	}
	if held32(1<<40) != math.MaxUint32 || held32(-1) != math.MaxUint32 ||
		held32(7) != 7 || kind16(int32(stream.Call)) != int16(stream.Call) {
		t.Error(held32(1<<40), held32(-1), held32(7))
	}
}

// TestAStringReadWhereItIsIsNotWritten reads inputs that are constants,
// which lie where nothing may write.
//
//	tests: bytesOf, view, parsed, digestOf
//	behaviour: reading a string as bytes, without a copy, writes none of it
//	anti-test of: TestSpelled
//	ft:id=karl.recall.fits.read_only
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAStringReadWhereItIsIsNotWritten(t *testing.T) {
	t.Parallel()
	const input = `{"file_path":"a\/b.go","q":"x\n\"y\" é \u00e9"}`
	const want = input + ""
	e := call("Read", input)
	text, names := taken(e)
	if digestOf(e) == (digest{}) || text == "" || names.met["a/b.go"] == 0 ||
		input != want || e.GetCall().GetInput() != want {
		t.Error(text, names.met)
	}
}
