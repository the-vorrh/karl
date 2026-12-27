package stream

import vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"

// kinds is how far apart the kinds of two sorts of event are numbered. It
// leaves room for every kind of turn between them.
const kinds = 100

// Kind is which of vulture's events one is, and for a turn, which kind of
// turn. It is stored, so its numbers follow vulture's field numbers, which
// never change meaning.
type Kind int32

// The kinds of event that are not turns.
const (
	Call     = Kind(vulturev1.Event_Call_case) * kinds
	Result   = Kind(vulturev1.Event_Result_case) * kinds
	Boundary = Kind(vulturev1.Event_Boundary_case) * kinds
	Finding  = Kind(vulturev1.Event_Finding_case) * kinds
	Record   = Kind(vulturev1.Event_Record_case) * kinds
	Name     = Kind(vulturev1.Event_Name_case) * kinds
	Refusal  = Kind(vulturev1.Event_Refusal_case) * kinds
	Usage    = Kind(vulturev1.Event_Usage_case) * kinds
)

// Turn is the kind of a turn of one of vulture's kinds.
func Turn(kind vulturev1.TurnKind) Kind {
	return Kind(vulturev1.Event_Turn_case)*kinds + Kind(kind)
}

// KindOf is the kind of an event, or zero when nothing is set in it.
func KindOf(event *vulturev1.Event) Kind {
	if event.HasTurn() {
		return Turn(event.GetTurn().GetKind())
	}
	return Kind(event.WhichOf()) * kinds
}
