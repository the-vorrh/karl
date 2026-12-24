// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package generate

import "testing"

// TestNoRoomPanics plants where nothing has room.
//
//	tests: planter.place
//	behaviour: a fact with no place to go is a panic and is not dropped
//	anti-test of: TestRoom
//	ft:id=karl.generate.no_room
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestNoRoomPanics(t *testing.T) {
	t.Parallel()
	m := New(Plan{})
	p := &planter{m: m, r: m.draw(0, 0)}
	defer func() {
		if recover() == nil {
			t.Fatal("a fact went nowhere")
		}
	}()
	full := &m.sessions[0]
	for i := range full.events {
		full.plants[i] = plant{}
	}
	p.place([]*session{full}, says, plant{})
}

// TestRoomy offers a session that is full beside one that is not.
//
//	tests: planter.roomy, planter.open
//	behaviour: only sessions with a free place of the sort are offered
//	ft:id=karl.generate.roomy
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestRoomy(t *testing.T) {
	t.Parallel()
	m := New(Plan{})
	p := &planter{m: m, r: m.draw(0, 0)}
	full, free := &m.sessions[0], &m.sessions[1]
	for i := range full.events {
		full.plants[i] = plant{}
	}
	got := p.roomy([]*session{full, free}, says)
	if len(got) != 1 || got[0] != free {
		t.Fatalf("offered %d sessions", len(got))
	}
}
