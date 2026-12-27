package recall

import (
	"cmp"
	"context"
	"encoding/hex"
	"math"
	"slices"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// unreadKinds are the findings that mean something was not read: a line
// that is not JSON, one longer than the reader takes, and a last line cut
// off.
//
// The rest say that what was read was odd: no time, a type or field not
// known, a field of the wrong type, a summary not found. Those come with
// every new version of a harness, and would be said of every answer.
var unreadKinds = []vulturev1.FindingKind{
	vulturev1.FindingKind_FINDING_KIND_UNREADABLE,
	vulturev1.FindingKind_FINDING_KIND_OVER_CAP,
	vulturev1.FindingKind_FINDING_KIND_TORN,
}

// gap is one place where something was not read.
type gap struct {
	id int64
	// at is its time in microseconds, or untimed.
	at  int64
	ref digest
	// held numbers the set of sessions holding it.
	held int32
}

// eventID is the finding that says so.
func (g gap) eventID() int64 { return g.id }

// Gaps is what of a span could not be read.
type Gaps struct {
	// N is how many places.
	N int
	// Refs are the newest two of them.
	Refs []string
}

// refsGiven is the most places Gaps names.
const refsGiven = 2

// miss keeps a finding, if it means something was not read.
func (st *state) miss(s store.Stored) {
	if !slices.Contains(unreadKinds, s.Event.GetFinding().GetKind()) {
		return
	}
	g := gap{id: s.ID, at: untimed, held: st.join(s.ID, s.Held)}
	st.orphan(s.ID, g.held)
	g.ref = refDigest(s.Ref)
	if !s.Time.IsZero() {
		g.at = s.Time.UnixMicro()
	}
	st.gaps = append(st.gaps, g)
}

// seen is a gap as a span sees it: an untaken finding of no one's role.
func (st *state) seen(g gap) note {
	return note{at: g.at, held: g.held,
		kind: int16(stream.Finding), role: noRole}
}

// Unreadable counts what of a span could not be read, as of the last
// follow. It asks the store nothing.
func (r *Recall) Unreadable(
	ctx context.Context, span stream.Span,
) (got Gaps, err error) {
	_, m := measure.Begin(ctx, "recall.unreadable")
	defer m.End(&err)
	in := r.gapsIn(span)
	got.N = len(in)
	slices.SortFunc(in, func(a, z gap) int {
		return cmp.Or(cmp.Compare(z.at, a.at), cmp.Compare(z.id, a.id))
	})
	for _, g := range in[:min(len(in), refsGiven)] {
		got.Refs = append(got.Refs, hex.EncodeToString(g.ref[:]))
	}
	return got, ctx.Err()
}

// gapsIn are the gaps a span takes in.
func (r *Recall) gapsIn(span stream.Span) []gap {
	// What could not be read was said by no one.
	span.Said = nil
	r.mu.RLock()
	defer r.mu.RUnlock()
	st := r.cur
	s := st.sieve(span)
	var in []gap
	for _, g := range st.gaps {
		if s.takes(st.seen(g)) {
			in = append(in, g)
		}
	}
	return in
}

// encodeGaps appends the gaps, after how many there are.
func encodeGaps(b []byte, gaps []gap) []byte {
	b = appendNumbers(b, int64(len(gaps)))
	for _, g := range gaps {
		b = appendNumbers(b, g.id, g.at, int64(g.held))
		b = append(b, g.ref[:]...)
	}
	return b
}

// decodeGaps reads the gaps.
func decodeGaps(r *reader) []gap {
	var gaps []gap
	for range r.count() {
		g := gap{id: r.id(), at: r.id(), held: r.index(math.MaxInt32)}
		ref := r.bytes(len(digest{}))
		if ref == nil {
			break
		}
		g.ref = digest(ref)
		gaps = append(gaps, g)
	}
	return gaps
}
