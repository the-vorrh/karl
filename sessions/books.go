package sessions

import (
	"context"
	"strconv"

	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// books keep the account of a session's reads.
type books struct {
	// now is of the read under way, and done of the last one ranged to
	// its end.
	now  *accountant
	done stream.Account
	// before is how many units a database had as the read began.
	before int64
}

// open starts the account of a read.
func (asked reading) open() {
	*asked.books = books{now: &accountant{
		isLines: asked.platform == claude || asked.platform == codex,
		byID:    asked.platform == gemini}}
	if unitsOf[asked.platform] != "" {
		asked.books.before = asked.rows()
	}
}

// rows counts a database's units, or gives none for one that cannot be
// asked, which then does not add up.
func (asked reading) rows() int64 {
	n, err := unitsIn(context.Background(), asked.session.GetPath(),
		asked.platform, asked.session.GetId())
	if err != nil {
		return 0
	}
	return n
}

// shut ends the account of a read that reached the end.
func (asked reading) shut() {
	a := asked.books.now
	a.settle()
	switch {
	case unitsOf[asked.platform] != "":
		a.account.Units = asked.rows()
		a.account.Settling = a.account.Units != asked.books.before
	case asked.platform == gemini:
		n, err := geminiIDs(asked.session.GetPath())
		if err == nil {
			a.account.Units = n + a.placed
		}
	}
	asked.books.done = a.close()
}

// account is that of the last read ranged to its end.
func (asked reading) account() stream.Account { return asked.books.done }

// unit numbers the unit an event is of: the line or row it cites, and for
// Gemini, whose messages move, each message as it is first met.
func (a *accountant) unitOf(of *vulturev1.Event) int64 {
	cite := vulture.Cite(of)
	if !a.byID {
		return cite.GetLine()
	}
	id := cite.GetRecord()
	if id == "" {
		return a.place(of, cite.GetLine())
	}
	return a.number(id)
}

// place numbers a row with no id by its line. Its record makes a unit of
// it, or word that it could not be read; the file's own header makes none.
func (a *accountant) place(of *vulturev1.Event, line int64) int64 {
	// No id begins with a NUL, so no message can share a place's name.
	at := "\x00" + strconv.FormatInt(line, 10)
	if n, ok := a.ids[at]; ok {
		return n
	}
	row := of.HasRecord() && of.GetRecord().GetType() != headerRecord
	if !row && !found(unreadableKinds...)(of) {
		return 0
	}
	a.placed++
	return a.number(at)
}

// number gives the number of the unit so named, making it the next if the
// name is new.
func (a *accountant) number(name string) int64 {
	if a.ids == nil {
		a.ids = map[string]int64{}
	}
	n, ok := a.ids[name]
	if !ok {
		n = int64(len(a.ids)) + 1
		a.ids[name] = n
	}
	return n
}

// headerRecord is the type vulture gives a Gemini file's own record.
const headerRecord = "header"
