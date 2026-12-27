package sessions

import (
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// renumbered is a copy of an event with every line it cites put right.
// It is a copy because vulture shares a cite between the events naming it.
func renumbered(of *vulturev1.Event,
	line func(int64) int64) *vulturev1.Event {
	made, _ := proto.Clone(of).(*vulturev1.Event)
	recite(made.ProtoReflect(), line)
	return made
}

// recite puts right the cites anywhere within a message, so that one in a
// field vulture adds later is not missed.
func recite(in protoreflect.Message, line func(int64) int64) {
	if cite, ok := in.Interface().(*vulturev1.Cite); ok {
		cite.SetLine(line(cite.GetLine()))
		return
	}
	type field = protoreflect.FieldDescriptor
	in.Range(func(f field, value protoreflect.Value) bool {
		switch {
		case f.Kind() != protoreflect.MessageKind || f.IsMap():
		case f.IsList():
			for i := range value.List().Len() {
				recite(value.List().Get(i).Message(), line)
			}
		default:
			recite(value.Message(), line)
		}
		return true
	})
}
