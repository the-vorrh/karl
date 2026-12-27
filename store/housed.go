package store

// The sessions that began in one place, for an agent that comes back there.

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/measure"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// Housed is a session and the project its harness keeps it under.
type Housed struct {
	// Key names the session, and Native is its harness's id for it.
	Key, Platform, Native string
	// Called is its name now, or empty.
	Called string
	// First and Last are when it was first and last heard from.
	First, Last time.Time
}

// housed reads the sessions heard from that are no subagent's, latest first.
const housed = `
SELECT key, platform, native, called, about, first_at, last_at FROM sessions
WHERE parent = '' AND last_at IS NOT NULL ORDER BY last_at DESC, key`

// Housed returns the sessions a harness keeps under any of the projects, the
// last heard from first. Subagents are left out. The project is in what is
// packed about a session, so every session's is unpacked: a few thousand take
// little time.
func (s *Store) Housed(
	ctx context.Context, projects ...string,
) (got []Housed, err error) {
	ctx, m := measure.Begin(ctx, "store.housed")
	defer m.End(&err)
	rows, err := s.pool.Query(ctx, housed)
	if err != nil {
		return nil, fmt.Errorf("store: housed: %w", err)
	}
	var h Housed
	var about []byte
	to := []any{into(&h.Key), into(&h.Platform), into(&h.Native),
		into(&h.Called), &about, &h.First, &h.Last}
	_, err = pgx.ForEachRow(rows, to, func() error {
		var of vulturev1.Session
		if err := proto.Unmarshal(about, &of); err != nil {
			return fmt.Errorf("%s: %w: %w", h.Key, ErrDamaged, err)
		}
		if slices.Contains(projects, of.GetProject()) {
			got = append(got, h)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: housed: %w", err)
	}
	return got, nil
}
