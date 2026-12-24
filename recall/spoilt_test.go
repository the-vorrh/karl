// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"errors"
	"slices"
	"testing"
)

// refers reports whether everything a kept state points at is there.
func refers(st *state, lefts []left) bool {
	within := func(n, count int) bool { return n >= 0 && n < count }
	held := func(set int32) bool {
		return within(int(set), len(st.roster.sets))
	}
	dir := func(n uint32) bool { return int(n) < len(st.paths.dirs.all) }
	all := true
	for _, g := range st.gaps {
		all = all && held(g.held)
	}
	for _, u := range st.damaged {
		all = all && held(u.held)
	}
	for _, set := range st.roster.sets {
		for _, n := range set {
			all = all && within(int(n), len(st.roster.seats))
		}
	}
	for _, stays := range st.paths.stays {
		for _, s := range stays {
			all = all && dir(s.dir)
		}
	}
	for _, n := range st.paths.starts {
		all = all && dir(n)
	}
	for _, l := range lefts {
		for _, c := range l.changed {
			all = all && held(c.held) && c.session >= -1 &&
				int(c.session) < len(st.sessions)
		}
	}
	return all
}

// wrongs are what each byte is made in turn: every small number, which the
// counts and the numbers pointing elsewhere are written as, its neighbours,
// and the ends of a byte.
func wrongs(was byte) []byte {
	all := []byte{was - 2, was - 1, was + 1, was + 2, 0x7f, 0x80, 0xff}
	for small := range byte(32) {
		all = append(all, small)
	}
	return all
}

// TestASpoiltManifestIsRefused keeps a state with something of every kind
// in it, then spoils what was kept: every byte in turn to every sort of
// wrong value, every cut, and a byte too many.
//
//	tests: decode, state.decodeLeft, state.sound, decodePaths, decodeRoster
//	behaviour: what is spoilt is refused, or else points at nothing absent
//	anti-test of: TestWhatIsKeptComesBackOrIsRefused
//	ft:id=karl.recall.kept.spoilt
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestASpoiltManifestIsRefused(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.add(moved("/w"))
	p.add(call("Read", `{"file_path":"a.go"}`))
	p.add(moved("/w/sub"))
	p.add(gapped())
	p.hold(at(9000), turn("fox shared"), "one", "two")
	p.in("bad", "fox two")
	p.spoil("bad")
	st := fresh(t, p).current()
	st.orphans[999] = true
	// The least that a change can be, and something more.
	st.pieces[0].own()[0] = change{0, -1}
	st.pieces[0].own()[1] = change{1, 0}
	good, segments := encode(st, 0), len(st.pieces)
	got, lefts, err := decode(good, segments)
	if err != nil || !refers(got, lefts) || len(got.gaps) == 0 ||
		len(got.damaged) == 0 || len(got.roster.sets) < 3 ||
		len(got.paths.stays) == 0 {
		t.Fatal("what was kept:", err, got)
	}
	for length := range good {
		if _, _, err := decode(good[:length], segments); !errors.Is(err,
			errUnusable) {
			t.Fatal("cut to", length, "bytes:", err)
		}
	}
	_, _, err = decode(append(slices.Clone(good), 0), segments)
	if !errors.Is(err, errUnusable) {
		t.Error("a byte too many:", err)
	}
	for i, was := range good {
		for _, wrong := range wrongs(was) {
			b := slices.Clone(good)
			b[i] = wrong
			got, lefts, err := decode(b, segments)
			switch {
			case err == nil && !refers(got, lefts):
				t.Fatalf("byte %d as %#x was believed", i, wrong)
			case err == nil && i == 0 && wrong != was:
				t.Fatal("another version was read:", wrong)
			case err != nil && !errors.Is(err, errUnusable):
				t.Fatal(i, wrong, err)
			}
		}
	}
}
