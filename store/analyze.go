package store

// After a large load Postgres knows nothing of what is new, and plans badly
// until autovacuum looks, which may be minutes: a search was ten times
// slower. So the store has the tables analyzed once enough has been added.
//
// It does so after a write has returned, one run at a time. Analyzing takes
// no lock that a write or a read waits for, and reads a sample, so its cost
// does not grow with the store. It is timed as store.analyze.

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/measure"
)

const (
	// staleFloor is the fewest events added that are worth a run.
	staleFloor = 2000
	// staleShare is how much of what is known must be added again: a
	// fifth, so that runs grow further apart as the store grows.
	staleShare = 5
)

// planned are the tables whose plans depend on their statistics. Blocks are
// read by their ids, which needs none.
const planned = `ANALYZE events, places, sessions, counts`

// estimated is how many events the last statistics saw, or none.
const estimated = `SELECT greatest(reltuples, 0)::bigint
	FROM pg_class WHERE oid = 'events'::regclass`

// grown counts events just committed, and starts a look at the statistics
// when there may be enough of them.
func (s *Store) grown(ctx context.Context, added int) {
	total := s.added.Add(int64(added))
	if total < s.due.Load() || !s.analyzing.CompareAndSwap(false, true) {
		return
	}
	apart := measure.Apart(ctx)
	s.background.Go(func() {
		defer s.analyzing.Store(false)
		s.freshen(apart)
	})
}

// freshen analyzes if what was added is a fair share of what is known, and
// sets when to look again. A run that fails is timed as failed, and tried
// again after as much more has been added.
func (s *Store) freshen(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	conn, err := s.apart(ctx)
	if err != nil {
		return
	}
	// Closing fails only for a connection that is lost already.
	defer func() { _ = conn.Close(ctx) }()
	var known int64
	if err := conn.QueryRow(ctx, estimated).Scan(&known); err != nil {
		return
	}
	added := s.added.Load()
	if due := max(s.floor, known/staleShare); added < due {
		s.due.Store(due)
		return
	}
	if known, err := analyze(ctx, conn); err == nil {
		s.added.Add(-added)
		s.due.Store(max(s.floor, known/staleShare))
	} else {
		s.due.Store(added + s.floor)
	}
}

// apart opens a connection of the analyze's own. Lent one of the pool's,
// it would take the writer's, and the next write would open another: two
// server processes, each keeping the memory it has used.
func (s *Store) apart(ctx context.Context) (*pgx.Conn, error) {
	return pgx.ConnectConfig(ctx, s.pool.Config().ConnConfig)
}

// analyze refreshes the statistics, and says how many events they saw.
func analyze(ctx context.Context, conn *pgx.Conn) (known int64, err error) {
	ctx, m := measure.Begin(ctx, "store.analyze")
	defer m.End(&err)
	if _, err = conn.Exec(ctx, planned); err != nil {
		return 0, err
	}
	err = conn.QueryRow(ctx, estimated).Scan(&known)
	return known, err
}
