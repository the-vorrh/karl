package export

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

//go:generate -command mock go tool mockgen -package exportmock
//go:generate mock -destination exportmock/store.go . Store

// Store is what an export reads, which *store.Store has.
type Store interface {
	Standing(ctx context.Context) ([]store.Standing, error)
	Identify(ctx context.Context, asked string) ([]store.Identity, error)
	Span(ctx context.Context, span stream.Span, limit int) (
		[]store.Stored, error)
}

// leftDamaged counts events that karl holds and cannot read.
const leftDamaged = "events karl cannot read"

// damaged reports an error that still gave what could be read.
func damaged(err error) bool {
	var damage *store.Damage
	return errors.As(err, &damage)
}

// writer writes conversations one after another, keeping what it takes to
// make one for the next, so that an export of any length leaves the garbage
// collector little to do. The collector's work is not paced, so it is what
// would take the export past its share of a core.
type writer struct {
	out *bufio.Writer
	enc *jsontext.Encoder
	writing
	// items are the messages of the conversation in hand, in order, and
	// order those of its nodes, by id.
	items []item
	order []int
	// root is the id of its root, at the node being written and kid its
	// one child.
	root string
	at   node
	kid  [1]string
}

// Write writes the sessions picked to out, one conversation at a time, and
// calls paced after each. An error leaves the export cut short.
func Write(
	ctx context.Context, out io.Writer, s Store, pick Pick, paced func(),
) (Counts, error) {
	var counts Counts
	keys, err := pick.keys(ctx, s)
	if err != nil {
		return counts, err
	}
	x := &writer{out: bufio.NewWriter(out),
		enc: jsontext.NewEncoder(io.Discard)}
	x.counts, x.tools = &counts, map[string]string{}
	// #nosec G104 -- bufio keeps the first error, which Flush gives
	x.out.WriteString("[")
	for _, key := range keys {
		if err := x.write(ctx, s, key); err != nil {
			return counts, fmt.Errorf("export: %s: %w", key, err)
		}
		if paced != nil {
			paced()
		}
	}
	// #nosec G104 -- bufio keeps the first error, which Flush gives
	x.out.WriteString("]\n")
	return counts, x.out.Flush()
}

// write writes one session, if it has anything to write.
func (x *writer) write(ctx context.Context, s Store, key string) error {
	events, err := s.Span(ctx, stream.Span{
		Who: []stream.Who{{Session: key}}}, math.MaxInt)
	var damage *store.Damage
	if errors.As(err, &damage) {
		for range damage.IDs {
			x.counts.left(leftDamaged)
		}
	} else if err != nil {
		return err
	}
	c, any := x.build(key, events)
	if !any {
		x.counts.left(leftEmpty)
		return nil
	}
	if x.counts.Conversations > 0 {
		// #nosec G104 -- bufio keeps the first error, which Flush gives
		x.out.WriteString(",\n")
	}
	x.counts.Conversations++
	return x.encode(key, c)
}

// unbroken writes what it is given without its line breaks. The encoder
// ends each value with one, which is not wanted between a conversation and
// its comma; JSON written compactly has no other.
type unbroken struct{ to io.Writer }

// Write writes all of p but its line breaks.
func (u unbroken) Write(p []byte) (int, error) {
	for rest := p; len(rest) > 0; {
		line, after, _ := bytes.Cut(rest, []byte{'\n'})
		if _, err := u.to.Write(line); err != nil {
			return 0, err
		}
		rest = after
	}
	return len(p), nil
}

// encode writes a conversation as it goes, one node after another, so that
// it is never held whole as text.
func (x *writer) encode(key string, c conversation) error {
	// Each id is written once, so the encoder need not keep them all to
	// see that they are.
	x.enc.Reset(unbroken{x.out}, jsontext.AllowDuplicateNames(true))
	x.root = idOf(key + "/root")
	x.arrange()
	current := x.id(len(x.items) - 1)
	err := x.head(c, current)
	for k, i := range x.order {
		// Of nodes with one id, the last stands, as in a map.
		if k+1 < len(x.order) && x.id(x.order[k+1]) == x.id(i) {
			continue
		}
		err = errors.Join(err, x.node(i))
	}
	return errors.Join(err, x.enc.WriteToken(jsontext.EndObject),
		x.enc.WriteToken(jsontext.EndObject))
}

// id is the id of the i-th node of the line, the root being before the
// first.
func (x *writer) id(i int) string {
	if i < 0 {
		return x.root
	}
	return x.items[i].id
}

// arrange puts the nodes in the order of their ids, which is the order they
// are written in.
func (x *writer) arrange() {
	x.order = x.order[:0]
	for i := range len(x.items) + 1 {
		x.order = append(x.order, i-1)
	}
	slices.SortStableFunc(x.order, func(a, z int) int {
		return strings.Compare(x.id(a), x.id(z))
	})
}

// head writes what is said of a conversation, and opens its nodes.
func (x *writer) head(c conversation, current string) error {
	name, text := jsontext.String, jsontext.String
	err := errors.Join(x.enc.WriteToken(jsontext.BeginObject),
		x.enc.WriteToken(name("id")), x.enc.WriteToken(text(c.ID)),
		x.enc.WriteToken(name("conversation_id")),
		x.enc.WriteToken(text(c.Also)),
		x.enc.WriteToken(name("title")),
		x.enc.WriteToken(text(c.Title)),
		x.enc.WriteToken(name("create_time")),
		x.enc.WriteValue(c.Created))
	return errors.Join(err, x.enc.WriteToken(name("update_time")),
		x.enc.WriteValue(c.Updated),
		x.enc.WriteToken(name("current_node")),
		x.enc.WriteToken(text(current)),
		x.enc.WriteToken(name("mapping")),
		x.enc.WriteToken(jsontext.BeginObject))
}

// node writes the i-th node of the line under its id.
func (x *writer) node(i int) error {
	x.at = node{ID: x.id(i), Children: x.kid[:0]}
	if i+1 < len(x.items) {
		x.kid[0] = x.items[i+1].id
		x.at.Children = x.kid[:]
	}
	switch {
	case i == 0:
		x.at.Parent, x.at.Message = &x.root, x.items[i].m
	case i > 0:
		x.at.Parent, x.at.Message = &x.items[i-1].id, x.items[i].m
	}
	return errors.Join(x.enc.WriteToken(jsontext.String(x.at.ID)),
		json.MarshalEncode(x.enc, &x.at))
}
