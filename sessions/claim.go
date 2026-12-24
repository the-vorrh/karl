package sessions

import (
	"bytes"
	"cmp"
	"encoding/json"
)

// claim is what is kept of a line until vulture has said what it made of
// it: whether it was blank, and the type it claims.
type claim struct {
	blank bool
	kind  string
}

// longestWord is the most held of a name or a type. A type as long as
// this is not given by name, and no name wanted is near it.
const longestWord = 64

// claimer reads each line's claim as its bytes go by, holding no line: a
// long one costs no more than a short one. It follows the top object's
// "type" and "subtype", and the "type" inside its "payload".
type claimer struct {
	// take is told of each whole line.
	take func(claim)
	// filled says the line is not blank, and top that it is an object.
	filled, top bool
	// depth counts the open objects and arrays, and under says the one
	// open at the second is the payload.
	depth int
	under bool
	// quoted, escaped and wanted are of the string now passing, and
	// naming says it is a member's name.
	quoted, escaped, wanted, naming bool
	held                            []byte
	// name and inner are of the member now read, outside and inside the
	// payload.
	name, inner            string
	kind, subtype, payload string
}

// claimOf is the claim of one whole line.
func claimOf(line []byte) (made claim) {
	reading := claimer{take: func(c claim) { made = c }}
	reading.read(bytes.TrimSuffix(line, []byte{'\n'}))
	reading.end()
	return made
}

// Write takes more of a transcript, so that a claimer can be teed to. A
// last line with no newline is not taken.
func (c *claimer) Write(chunk []byte) (int, error) {
	for rest := chunk; len(rest) > 0; {
		end := bytes.IndexByte(rest, '\n')
		if end < 0 {
			c.read(rest)
			break
		}
		c.read(rest[:end])
		c.end()
		rest = rest[end+1:]
	}
	return len(chunk), nil
}

// read takes more of a line.
func (c *claimer) read(more []byte) {
	for len(more) > 0 {
		if c.quoted {
			more = c.within(more)
			continue
		}
		c.mark(more[0])
		more = more[1:]
	}
}

// within takes what it can of a string, and gives what follows that. It
// looks only for quotes, and at the backslashes before each.
func (c *claimer) within(more []byte) []byte {
	part, rest := more, []byte(nil)
	if end := bytes.IndexByte(more, '"'); end >= 0 {
		part, rest = more[:end], more[end+1:]
	}
	slashes := len(part) - len(bytes.TrimRight(part, `\`))
	// A part that is all backslashes goes on from the one before.
	if slashes == len(part) && c.escaped {
		slashes++
	}
	c.hold(part)
	c.escaped = slashes%2 == 1
	switch {
	case rest == nil:
	case c.escaped:
		c.hold([]byte{'"'})
		c.escaped = false
	default:
		c.unquote()
	}
	return rest
}

// hold keeps the start of a string that is wanted.
func (c *claimer) hold(more []byte) {
	if c.wanted {
		room := max(0, longestWord-len(c.held))
		c.held = append(c.held, more[:min(room, len(more))]...)
	}
}

// mark takes a byte that is in no string.
func (c *claimer) mark(b byte) {
	switch b {
	case ' ', '\t', '\r':
		return
	case '{', '[':
		c.open(b)
	case '}', ']':
		c.shut()
	case ',':
		c.naming = c.followed()
	case ':':
		c.naming = false
	case '"':
		c.quote()
	}
	c.filled = true
}

// followed reports whether the members now passing are looked at.
func (c *claimer) followed() bool {
	return c.depth == 1 && c.top || c.depth == 2 && c.under
}

// open goes into an object or an array.
func (c *claimer) open(b byte) {
	c.depth++
	switch {
	case b != '{':
	case c.depth == 1 && !c.filled:
		c.top, c.naming = true, true
	case c.depth == 2 && c.top && c.name == "payload":
		c.under, c.naming = true, true
	}
}

// shut comes out of one.
func (c *claimer) shut() {
	if c.depth == 2 {
		c.under = false
	}
	c.depth--
}

// quote begins a string, held if it is a name or a type.
func (c *claimer) quote() {
	c.quoted, c.held = true, c.held[:0]
	typed := c.depth == 1 && (c.name == "type" || c.name == "subtype") ||
		c.depth == 2 && c.inner == "type"
	c.wanted = c.followed() && (c.naming || typed)
}

// unquote ends a string and puts it where it belongs.
func (c *claimer) unquote() {
	c.quoted = false
	if !c.wanted {
		return
	}
	said := plainly(c.held)
	switch {
	case c.naming && c.depth == 1:
		c.name = said
	case c.naming:
		c.inner = said
	case c.depth == 2:
		c.payload = said
	case c.name == "type":
		c.kind = said
	default:
		c.subtype = said
	}
}

// plainly is a string's text with its escapes undone.
func plainly(raw []byte) string {
	if bytes.IndexByte(raw, '\\') < 0 {
		return string(raw)
	}
	var said string
	quoted := append(append([]byte{'"'}, raw...), '"')
	if json.Unmarshal(quoted, &said) != nil {
		return string(raw)
	}
	return said
}

// end tells of the line and begins another. One that is no whole object
// claims no type.
func (c *claimer) end() {
	made := claim{blank: !c.filled}
	if c.top && c.depth == 0 && !c.quoted {
		made.kind = typed(c.kind, cmp.Or(c.payload, c.subtype))
	}
	c.take(made)
	*c = claimer{take: c.take, held: c.held[:0]}
}
