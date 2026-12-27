package serve

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/the-vorrh/karl/sentinel"
)

// Failure is something that could not be read or stored.
type Failure struct {
	// Origin is where: a path or a session.
	Origin string `json:"origin"`
	Reason string `json:"reason"`
}

// Cause is what holds karl back, of which the first that applies is said.
type Cause string

// The causes. Failing is sources that could not be read, which karl does
// not try again until they change.
const (
	Database Cause = "database"
	Disk     Cause = "disk"
	Loading  Cause = "loading"
	Index    Cause = "index"
	Waiting  Cause = "waiting"
	Failing  Cause = "failing"
)

// Currency is how far what karl says can be taken to be everything.
type Currency struct {
	// Behind says something there is to know may not be in an answer.
	Behind bool `json:"behind"`
	// Cause is what holds it back, and empty when nothing does.
	Cause Cause `json:"cause,omitempty"`
	// Why says what is behind, or is empty.
	Why string `json:"why,omitempty"`
	// Current is when karl last had everything that could be read, or zero.
	Current time.Time `json:"current"`
	// Waiting counts sources found changed and not yet collected, and
	// Failed those that could not be read or stored.
	Waiting int `json:"waiting"`
	Failed  int `json:"failed"`
}

// Status is what karl is doing.
type Status struct {
	Currency
	Doing string `json:"doing"`
	// Read counts the sources stored since this process started.
	Read     int       `json:"read"`
	Failures []Failure `json:"failures,omitempty"`
	// Trouble has what is wrong with the database, the index or the disk.
	Trouble    []string `json:"trouble,omitempty"`
	IndexBytes int64    `json:"index_bytes"`
	FreeBytes  uint64   `json:"free_bytes"`
	MinFree    uint64   `json:"min_free_bytes"`
	// Sentinels is what is wrong or new with what was taken in.
	Sentinels sentinel.Report `json:"sentinels"`
}

// state is what the work tells of itself, under the server's mu.
type state struct {
	// parts are zero until they are made.
	parts Parts
	doing string
	// current is when a pass last left nothing waiting.
	current time.Time
	waiting int
	read    int
	// listing has what could not be listed, by lister, and failed what
	// could not be collected.
	listing map[int][]Failure
	failed  []Failure
	// passes is what has been looked at and what came of it.
	passes passes
	// trouble is what is wrong, by what it is wrong with.
	trouble map[string]error
	// report is what the sentinels last said.
	report sentinel.Report
}

// rereading is the trouble of an index part of which is being read again,
// which mends itself.
const rereading = "part of the search index is being read again; answers " +
	"may miss matches until it is done"

// advice says what to do about a trouble.
var advice = map[string]string{
	"database": "the database is not answering; start Postgres and karl " +
		"will carry on by itself",
	"index": "the search index could not be brought up to date",
	"disk": "the disk is nearly full, so nothing more is collected " +
		"until there is room",
}

// setup says what to do about a database that did answer, and would not have
// karl, by the code it gave. To be told to start Postgres then would be
// to look in the wrong place.
var setup = map[string]string{
	"3D000": "Postgres is up, but it has no database of that name; make " +
		"one with createdb, and karl will carry on by itself",
	"28000": "Postgres is up, but does not let this user in; look at " +
		"database in karl's config",
	"28P01": "Postgres is up, but the password in karl's config is not " +
		"the right one",
}

// advised is what to do about a trouble, by what is wrong and how it was
// said.
func advised(of string, err error) string {
	var said interface{ SQLState() string }
	if of == "database" && errors.As(err, &said) {
		return cmp.Or(setup[said.SQLState()], advice[of])
	}
	return advice[of]
}

// Status says what karl is doing. It may be called at any time.
func (s *Server) Status() Status {
	free, _ := s.free()
	s.mu.Lock()
	defer s.mu.Unlock()
	var size int64
	if bytes := s.state.parts.IndexBytes; bytes != nil {
		size = bytes()
	}
	failures := s.state.failures()
	troubles := s.state.troubles()
	if short := s.state.parts.Rereading; short != nil && short() {
		troubles = append(troubles, rereading)
	}
	return Status{
		Currency: s.state.currency(len(failures)),
		Doing:    cmp.Or(s.state.doing, "starting"),
		Read:     s.state.read, Failures: failures,
		Trouble:    troubles,
		IndexBytes: size, FreeBytes: free, MinFree: s.config.MinFree,
		Sentinels: s.state.report,
	}
}

// free is the free disk, when the parts are there to say.
func (s *Server) free() (uint64, error) {
	s.mu.Lock()
	free := s.state.parts.Free
	s.mu.Unlock()
	if free == nil {
		return 0, nil
	}
	return free()
}

// troubles lists what is wrong, each with what to do about it.
func (st *state) troubles() []string {
	var all []string
	for of, err := range st.trouble {
		all = append(all, fmt.Sprintf("%s: %v", advised(of, err), err))
	}
	slices.Sort(all)
	return all
}

// failures lists what could not be listed or collected, by origin.
func (st *state) failures() []Failure {
	all := slices.Clone(st.failed)
	for _, listed := range st.listing {
		all = append(all, listed...)
	}
	slices.SortFunc(all, func(a, b Failure) int {
		return cmp.Or(cmp.Compare(a.Origin, b.Origin),
			cmp.Compare(a.Reason, b.Reason))
	})
	return all
}

// currency says how far behind karl is, and the first reason why.
func (st *state) currency(failed int) Currency {
	c := Currency{Current: st.current, Waiting: st.waiting, Failed: failed}
	switch {
	case st.trouble["database"] != nil:
		c.Cause = Database
		c.Why = advised("database", st.trouble["database"])
	case st.trouble["disk"] != nil:
		c.Cause, c.Why = Disk, advice["disk"]
	case st.current.IsZero():
		c.Cause = Loading
		c.Why = "karl has not yet been through everything once"
	case st.trouble["index"] != nil:
		c.Cause, c.Why = Index, advice["index"]
	case st.waiting > 0:
		c.Cause = Waiting
		c.Why = fmt.Sprintf("%d sources have newer lines to read",
			st.waiting)
	case failed > 0:
		c.Cause = Failing
		c.Why = fmt.Sprintf("%d sources could not be read", failed)
	}
	c.Behind = c.Cause != ""
	return c
}

// currency is how current karl is now.
func (s *Server) currency() Currency {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.currency(len(s.state.failures()))
}

// change runs a change to the state under its lock.
func (s *Server) change(f func(*state)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.state)
}

// publish makes the parts there for questions.
func (s *Server) publish(parts Parts) {
	s.change(func(st *state) { st.parts = parts })
}

// doing records what the work is at.
func (s *Server) doing(what string) {
	s.change(func(st *state) { st.doing = what })
}

// finish records that nothing is left waiting.
func (s *Server) finish() {
	s.change(func(st *state) { st.current, st.doing = s.now(), "waiting" })
}

// took counts a source stored.
func (s *Server) took() {
	s.change(func(st *state) { st.read++ })
}

// list records what a lister could not list.
func (s *Server) list(lister int, failures []Failure) {
	s.change(func(st *state) {
		if st.listing == nil {
			st.listing = map[int][]Failure{}
		}
		st.listing[lister] = failures
	})
}

// count records what waits and what has failed.
func (s *Server) count(groups []*group) {
	waiting := 0
	var failed []Failure
	for _, g := range groups {
		waiting += len(g.pending)
		for _, f := range g.failed {
			failed = append(failed, f)
		}
	}
	s.change(func(st *state) { st.waiting, st.failed = waiting, failed })
}

// note records or clears a trouble, and logs when one comes or goes.
func (s *Server) note(of string, err error) {
	var had bool
	s.change(func(st *state) {
		had = st.trouble[of] != nil
		if err == nil {
			delete(st.trouble, of)
			return
		}
		st.trouble[of] = err
	})
	switch {
	case err != nil && !had:
		s.log.Warn(advice[of], "error", err.Error())
	case err == nil && had:
		s.log.Info("put right", "what", of)
	}
}

// room says whether there is free disk enough to collect. Free space that
// cannot be read counts as none.
func (k *keeper) room() bool {
	free, err := k.parts.Free()
	if err == nil && free < k.config.MinFree {
		err = fmt.Errorf("%d bytes free, under the limit of %d",
			free, k.config.MinFree)
	}
	k.note("disk", err)
	return err == nil

}

// sentinels keeps what the sentinels said.
func (s *Server) sentinels(report sentinel.Report) {
	s.change(func(st *state) { st.report = report })
}

// concerns adds to an answer what of the sentinels' report bears on it.
func (s *Server) concerns(answer string) string {
	s.mu.Lock()
	report := s.state.report
	s.mu.Unlock()
	if words := sentinel.Concerns(report, answer); words != "" {
		return answer + "\n" + words
	}
	return answer
}
