package backup

// What a line of a backup is. Each is one JSON object with one member,
// which says what it is.

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"time"
	"unicode/utf8"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// version is the format's, on the first line.
const version = 1

// line is one line.
type line struct {
	Version int          `json:"karl backup,omitzero"`
	Session *sessionLine `json:"session,omitzero"`
	Event   *eventLine   `json:"event,omitzero"`
	Name    *nameLine    `json:"name,omitzero"`
	Mark    *markLine    `json:"mark,omitzero"`
	End     *endLine     `json:"end,omitzero"`
}

// bytesAs is bytes that are mostly text, written as a string when they are
// UTF-8 and as {"base64": ...} when they are not.
type bytesAs []byte

// coded is the second of those.
type coded struct {
	Base64 []byte `json:"base64"`
}

// MarshalJSON writes them.
func (b bytesAs) MarshalJSON() ([]byte, error) {
	if utf8.Valid(b) {
		return json.Marshal(string(b))
	}
	return json.Marshal(coded{b})
}

// UnmarshalJSON reads them.
func (b *bytesAs) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '{' {
		var c coded
		err := json.Unmarshal(data, &c)
		*b = c.Base64
		return err
	}
	var s string
	err := json.Unmarshal(data, &s)
	*b = bytesAs(s)
	return err
}

// micros is a time as a backup writes it: microseconds since 1970, which
// holds every time Postgres does, as the text forms of JSON do not.
func micros(at *time.Time) *int64 {
	if at == nil {
		return nil
	}
	n := at.UnixMicro()
	return &n
}

// moment is the time again.
func moment(n *int64) *time.Time {
	if n == nil {
		return nil
	}
	at := time.UnixMicro(*n).UTC()
	return &at
}

// sessionLine is a session.
type sessionLine struct {
	ID         int64   `json:"sid"`
	Key        bytesAs `json:"key"`
	Platform   bytesAs `json:"platform"`
	Native     bytesAs `json:"native"`
	Parent     bytesAs `json:"parent"`
	About      []byte  `json:"about"`
	AboutTitle bytesAs `json:"about_title"`
	Called     bytesAs `json:"called"`
	Title      bytesAs `json:"title"`
	First      *int64  `json:"first,omitzero"`
	Last       *int64  `json:"last,omitzero"`
}

// eventLine is an event and who holds it.
type eventLine struct {
	ID     int64   `json:"id"`
	Ref    string  `json:"ref"`
	At     *int64  `json:"at,omitzero"`
	Kind   int32   `json:"kind"`
	Role   *int32  `json:"role,omitzero"`
	Medium bytesAs `json:"medium"`
	// Body is the event as protobuf's JSON, and Data its bytes as they are
	// stored, for one that JSON would not give back exactly.
	Body jsontext.Value `json:"body,omitzero"`
	Data []byte         `json:"data,omitzero"`
	Lost bool           `json:"lost,omitzero"`
	// Places are each a session, a position and a line.
	Places [][3]int64 `json:"places"`
	Block  *blockLine `json:"block,omitzero"`
}

// large is the longest event written as JSON. A longer one is written as its
// bytes, which holds far fewer copies of it at once.
const large = 1 << 20

// readable is an event's bytes as protobuf's JSON, when reading that back
// gives the same bytes. It does not for an event with a field this build
// does not know, which the JSON would leave out.
func readable(data []byte) (jsontext.Value, bool) {
	var event vulturev1.Event
	if len(data) > large || proto.Unmarshal(data, &event) != nil {
		return nil, false
	}
	body, err := protojson.Marshal(&event)
	if err != nil {
		return nil, false
	}
	again, err := stored(body)
	return body, err == nil && bytes.Equal(again, data)
}

// stored is the bytes of an event written as JSON.
func stored(body []byte) ([]byte, error) {
	var event vulturev1.Event
	if err := protojson.Unmarshal(body, &event); err != nil {
		return nil, err
	}
	return proto.Marshal(&event)
}

// blockLine says an event begins a run stored together.
type blockLine struct {
	Session int64 `json:"sid"`
	Results bool  `json:"results"`
}

// nameLine is a name a session was given.
type nameLine struct {
	Session  int64   `json:"sid"`
	Event    int64   `json:"event"`
	Position int64   `json:"position"`
	Kind     int32   `json:"kind"`
	Text     bytesAs `json:"text"`
}

// markLine is where a source was read to.
type markLine struct {
	Source bytesAs `json:"source"`
	Mark   bytesAs `json:"mark"`
}

// endLine is the last: the counts, and the hash of the lines before it.
type endLine struct {
	Counts
	SHA256 string `json:"sha256"`
}

// Counts is how many of each thing a backup holds.
type Counts struct {
	Sessions int `json:"sessions"`
	Events   int `json:"events"`
	Places   int `json:"places"`
	Names    int `json:"names"`
	Marks    int `json:"marks"`
	// Lost counts the events that could not be read when it was made.
	Lost int `json:"lost,omitzero"`
}
