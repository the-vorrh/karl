package lines

// What karl adds to each event: its key, its time and its position.

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// place is a case of event on one record.
type place struct {
	record string
	what   int
}

// keyer names the events of one conversation as they are read.
type keyer struct {
	platform, session string
	// seen counts the events of each case on each record.
	seen map[place]int
	// times are those of the records, and last the latest one read.
	times    map[string]time.Time
	last     time.Time
	position int64
}

// newKeyer is a keyer of a file's events.
func newKeyer(f file) *keyer {
	return &keyer{platform: f.platform, session: f.about.GetId(),
		seen: map[place]int{}, times: map[string]time.Time{}}
}

// item is an event with its key, time and position.
func (k *keyer) item(of *vulturev1.Event) stream.Item {
	record := vulture.Cite(of).GetRecord()
	if record == "" {
		record = unnamed(of)
	}
	what := int(of.WhichOf())
	k.seen[place{record, what}]++
	k.position++
	key := digest(k.platform, k.session, record, strconv.Itoa(what),
		strconv.Itoa(k.seen[place{record, what}]))
	return stream.Item{Key: k.platform + ":" + key,
		Time: k.when(of, record), Position: k.position, Event: of}
}

// when is an event's own time, or its record's, or the last before it.
func (k *keyer) when(of *vulturev1.Event, record string) time.Time {
	own := vulture.When(of)
	if own.IsZero() {
		if at, ok := k.times[record]; ok {
			return at
		}
		return k.last
	}
	if of.HasRecord() {
		k.times[record] = own
	}
	k.last = own
	return own
}

// unnamed stands for the record of an event that cites none: a digest of
// what it is, apart from where in the file it lay.
func unnamed(of *vulturev1.Event) string {
	same, _ := proto.Clone(of).(*vulturev1.Event)
	if at := vulture.Cite(same); at != nil {
		at.ClearLine()
	}
	text, _ := proto.MarshalOptions{Deterministic: true}.Marshal(same)
	return digest(string(text))
}

// digest is the hash of some parts, in hex.
func digest(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}
