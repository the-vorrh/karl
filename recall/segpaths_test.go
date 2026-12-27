// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"path/filepath"
	"testing"

	"github.com/the-vorrh/karl/search/segment"
)

// TestADeadCallNamesNoPath asks who named a path when the one call that did
// has since died.
//
//	tests: state.namedIn
//	behaviour: a removed call is not given as naming a path
//	anti-test of: TestNothingNamedIsMissed
//	ft:id=karl.recall.segpaths.dead
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestADeadCallNamesNoPath(t *testing.T) {
	t.Parallel()
	w, err := segment.Create(filepath.Join(t.TempDir(), "s"), fieldsSize,
		unsynced)
	if err != nil {
		t.Fatal(err)
	}
	w.Doc(1, 1, fields(note{}, caller{}))
	w.Dict(pathsName)
	w.Add(pathKey("a.go"), appendSteps(nil, []uint64{0}))
	s, err := w.Finish()
	if err != nil {
		t.Fatal(err)
	}
	one, err := newPiece(s)
	if err != nil {
		t.Fatal(err)
	}
	st := newState(0)
	st.pieces = []*piece{one}
	defer st.retire()
	alive := st.named("a.go").inOrder()
	one.part = one.part.Without(0)
	dead := st.named("a.go").inOrder()
	if len(alive) != 1 || len(dead) != 0 {
		t.Error(alive, "and once dead", dead)
	}
}
