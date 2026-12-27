package store

// What is done to an item before it is stored, and undone when it is read.
// An event is kept without the session and line of its cite, since those
// are one holder's, and a fork holds the same event at a line of its own.

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// refBytes is how much of a key's hash stands for the key.
const refBytes = 16

// prepared is one item ready to be stored.
type prepared struct {
	// ref stands for the key.
	ref []byte
	// at, kind, role and medium are what its row says of it.
	at     pgtype.Timestamptz
	kind   int32
	role   pgtype.Int4
	medium []byte
	// data is the event marshalled, without its holder's cite.
	data []byte
	// fresh is set by a write that finds the event is not yet stored.
	fresh bool
	// position and line are its place in the session.
	position, line int64
	// name is the name it gives, when it is one.
	name *vulturev1.Name
	// block, start and length say where it was laid.
	block         *openBlock
	start, length int
}

// refOf is the ref of a key.
func refOf(key string) []byte {
	sum := sha256.Sum256([]byte(key))
	return sum[:refBytes]
}

// prepareAll readies a session's items, keeping the first of each key and
// leaving out those whose refs are in given. It refuses what cannot be kept
// as given. The first item is at the index given among the source's.
func prepareAll(
	session stream.Session, items []stream.Item,
	first int, given map[string]bool,
) ([]prepared, error) {
	if session.Key == "" {
		return nil, errors.New("a session with no key")
	}
	if _, err := proto.Marshal(session.About); err != nil {
		return nil, fmt.Errorf("about the session: %w", err)
	}
	seen := make(map[string]bool, len(items))
	all := make([]prepared, 0, len(items))
	for i, item := range items {
		if seen[item.Key] || given[string(refOf(item.Key))] {
			continue
		}
		p, err := prepare(item)
		if err != nil {
			return nil, refused(first+i, item.Key, err)
		}
		seen[item.Key], all = true, append(all, p)
	}
	return all, nil
}

// refused names the item that cannot be kept, and why.
func refused(i int, key string, why error) error {
	return fmt.Errorf("item %d, key %q: %w", i, key, why)
}

// prepare readies one item. The caller's event is left as it was.
func prepare(item stream.Item) (prepared, error) {
	if item.Key == "" {
		return prepared{}, errors.New("an item with no key")
	}
	if item.Event == nil {
		return prepared{}, errors.New("an item with no event")
	}
	event, _ := proto.Clone(item.Event).(*vulturev1.Event)
	p := prepared{
		ref: refOf(item.Key), at: stamp(item.Time),
		kind:   int32(stream.KindOf(event)),
		medium: []byte(item.Medium), position: item.Position,
		name: event.GetName(), line: strip(event),
	}
	if event.HasTurn() {
		role := int32(event.GetTurn().GetRole())
		p.role = pgtype.Int4{Int32: role, Valid: true}
	}
	var err error
	p.data, err = proto.Marshal(event)
	p.length = len(p.data)
	return p, err
}

// stamp is a time as the store holds it: cut to the microsecond, and null
// when none was recorded.
func stamp(t time.Time) pgtype.Timestamptz {
	cut := t.Truncate(time.Microsecond)
	return pgtype.Timestamptz{Time: cut, Valid: !t.IsZero()}
}

// ownCite is the cite of the event itself, or nil. Every kind of event has
// it in a field of that name; other cites within one are left alone.
func ownCite(event *vulturev1.Event) *vulturev1.Cite {
	m := event.ProtoReflect()
	set := m.WhichOneof(m.Descriptor().Oneofs().ByName("of"))
	if set == nil {
		return nil
	}
	body := m.Get(set).Message()
	field := body.Descriptor().Fields().ByName("cite")
	if field == nil || !body.Has(field) {
		return nil
	}
	cite, _ := body.Get(field).Message().Interface().(*vulturev1.Cite)
	return cite
}

// strip empties the session and line of an event's cite and returns the
// line. A field that was set stays set, so that reading knows to fill it.
func strip(event *vulturev1.Event) int64 {
	cite := ownCite(event)
	if cite == nil {
		return 0
	}
	line := cite.GetLine()
	if cite.HasSession() {
		cite.SetSession("")
	}
	if cite.HasLine() {
		cite.SetLine(0)
	}
	return line
}

// restore fills in a stripped cite for one holder.
func restore(event *vulturev1.Event, holder Held) {
	cite := ownCite(event)
	if cite == nil {
		return
	}
	if cite.HasSession() {
		cite.SetSession(holder.Session.About.GetId())
	}
	if cite.HasLine() {
		cite.SetLine(holder.Line)
	}
}
