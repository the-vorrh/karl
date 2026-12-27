// Package store keeps vulture's events in Postgres, as vulture gives them.
// An event is stored once, and each session that holds it has a place for
// it. Ids rise in commit order, so a reader that follows them misses none.
//
// An event is marshalled and laid, with its neighbours, in a compressed
// block. A row keeps only what a span asks about; the rest is in the event.
//
// Times are held in UTC to the microsecond, which is all Postgres keeps:
// anything finer is cut off, and a zero time stays zero.
package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/the-vorrh/karl/store/internal/block"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// ErrNotFound says that nothing is stored under what was asked for.
var ErrNotFound = errors.New("store: not found")

// ErrShared says that Replace met a changed event that another session
// also holds, and so would have had to change that session too.
var ErrShared = errors.New("store: a shared event cannot change")

// ErrDamaged says that something stored is not what was written: a block
// that will not unpack or is missing, or bytes that are not an event. A
// database that fails is another error.
var ErrDamaged = block.ErrDamaged

// lockSpace is the first half of karl's advisory lock keys, which keeps
// them apart from any other locks taken in the same database.
const lockSpace int32 = 0x6b61726c

// stall is how long the server lets a transaction sit idle before ending
// it. A writer that hangs holds the lock every writer needs, so this bounds
// how long it can stop them all. A live one idles only for moments.
const stall = "60s"

// readCommitted lets each statement after a lock see what the lock's last
// holder committed, whatever the server's default isolation is.
var readCommitted = pgx.TxOptions{IsoLevel: pgx.ReadCommitted}

// snapshot gives every statement of a read the same view of the database,
// so that rows are read beside the blocks they point into.
var snapshot = pgx.TxOptions{
	IsoLevel:   pgx.RepeatableRead,
	AccessMode: pgx.ReadOnly,
}

// Store is one karl database. It is safe for concurrent use.
type Store struct {
	// pool holds the connections.
	pool *pgxpool.Pool
	// blocksRead counts the blocks unpacked to answer reads.
	blocksRead atomic.Int64
	// chunk is how many events one message carries, as chunkRows, and
	// batch the bytes of a replace held at once, as batchBytes.
	chunk, batch int
	// after is the bytes one answer of After holds, as afterBytes.
	after int
	// floor is the fewest events worth analyzing for, as staleFloor.
	floor int64
	// added counts events stored since the statistics were refreshed, and
	// due is how many it takes to look at them again.
	added, due atomic.Int64
	// analyzing is set while a look at the statistics is under way.
	analyzing atomic.Bool
	// background is what runs after a write has returned.
	background sync.WaitGroup
}

// Held is one session's hold on an event.
type Held struct {
	// Session is the session that holds it.
	Session stream.Session
	// Position is where it comes among that session's events.
	Position int64
	// Line is the line of that session's transcript it is on.
	Line int64
	// Name is what the session is called now, or empty.
	Name string
	// Title is what its conversation is called now, or empty.
	Title string
}

// Stored is an event, what the store adds to it, and who holds it.
type Stored struct {
	// ID rises with each commit, so it says how far a reader has got.
	ID int64
	// Ref names the event for good: a short hash of its key, in hex.
	Ref string
	// Time is when it happened, or zero when not recorded.
	Time time.Time
	// Medium is how it came. Empty is the harness.
	Medium string
	// Event is what happened. Its cite names the first holder.
	Event *vulturev1.Event
	// Held has every session holding the event, first stored first. The
	// sessions of one answer share what is known about them.
	Held []Held
}

// Open connects to the database at url, and makes its tables if need be.
func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := connect(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	if err := migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: schema: %w", err)
	}
	s := &Store{pool: pool, chunk: chunkRows, batch: batchBytes,
		after: afterBytes, floor: staleFloor}
	s.due.Store(staleFloor)
	return s, nil
}

// connect makes a pool of few connections, each of which costs the
// database memory of its own, and lets them go when idle.
//
// Its idle transactions are bounded, and its queries planned for the
// values they get: a plan made for any values ran a long list of
// sessions a hundred times slower.
//
// Each setting gives way to one in the url.
func connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	params := config.ConnConfig.RuntimeParams
	for name, value := range map[string]string{
		"idle_in_transaction_session_timeout": stall,
		"plan_cache_mode":                     "force_custom_plan",
	} {
		params[name] = cmp.Or(params[name], value)
	}
	few(config, url)
	return pgxpool.NewWithConfig(ctx, config)
}

// few has a pool hold few connections, and none for long that are idle.
func few(config *pgxpool.Config, url string) {
	if !strings.Contains(url, "pool_max_conns") {
		config.MaxConns = connections
	}
	if !strings.Contains(url, "pool_max_conn_idle_time") {
		config.MaxConnIdleTime = idle
		config.HealthCheckPeriod = idle / 2
	}
}

// connections is the most a pool holds: one to follow with, one to write
// with and one to answer with. idle is how long one unused is kept.
const (
	connections = 3
	idle        = 20 * time.Second
)

// Release closes the connections, each once it is idle, and the server
// processes behind them go with all they had kept. The next call opens
// another.
func (s *Store) Release() { s.pool.Reset() }

// Close waits for running calls, and for statistics being refreshed, and
// lets the connections go. Call it once no more writes are being made.
func (s *Store) Close() {
	s.background.Wait()
	s.pool.Close()
}
