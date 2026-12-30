package store

// The sessions an id means, as a person or an agent gives one.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/measure"
)

const (
	// idStart is the fewest characters of an id's start that mean it, as
	// many as a listing shows.
	idStart = 8
	// identityMost is the most sessions read for one id: enough to name a
	// few, and to know that there are several.
	identityMost = 4
)

// Identity is a session an id can mean.
type Identity struct {
	// Key is the session's, which no other has.
	Key string `json:"key"`
	// Platform and Native are its harness and the id that gave it.
	Platform string `json:"platform"`
	Native   string `json:"native"`
}

// byKey finds the session with a key. A test plans it, and byTheirID.
const byKey = `SELECT key, platform, native FROM sessions WHERE key = $1`

// byTheirID finds the sessions whose ids lie in a range, of one platform or of
// any. Those with the id at the range's start come first.
const byTheirID = `SELECT key, platform, native FROM sessions
	WHERE native >= $1 AND native < $2
	AND ($3::bytea = ''::bytea OR platform = $3)
	ORDER BY native, key LIMIT $4`

// Identify returns the sessions that asked can mean: a key, a platform's
// id, platform:id, or idStart or more of the start of an id. An id given
// whole means none that it only starts. None at all is no error.
func (s *Store) Identify(
	ctx context.Context, asked string,
) (got []Identity, err error) {
	ctx, m := measure.Begin(ctx, "store.identify")
	defer m.End(&err)
	got, err = s.identities(ctx, byKey, []byte(asked))
	if err != nil || len(got) > 0 {
		return got, err
	}
	platform, id, found := strings.Cut(asked, ":")
	if !found {
		platform, id = "", asked
	}
	if id == "" {
		return nil, nil
	}
	// The range is the id alone, or all that begin with it.
	end := id + "\x00"
	if len(id) >= idStart {
		end = id + "\xff"
	}
	got, err = s.identities(ctx, byTheirID, []byte(id), []byte(end),
		[]byte(platform), identityMost)
	return whole(got, id), err
}

// identities runs one of the two lookups.
func (s *Store) identities(
	ctx context.Context, sql string, args ...any,
) ([]Identity, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	var got []Identity
	var one Identity
	if err == nil {
		to := []any{into(&one.Key), into(&one.Platform),
			into(&one.Native)}
		_, err = pgx.ForEachRow(rows, to, func() error {
			got = append(got, one)
			return nil
		})
	}
	if err != nil {
		return nil, fmt.Errorf("store: identify: %w", err)
	}
	return got, nil
}

// whole keeps only the sessions that have the id whole, when any do.
func whole(got []Identity, id string) []Identity {
	if len(got) == 0 || got[0].Native != id {
		return got
	}
	return slices.DeleteFunc(got, func(i Identity) bool {
		return i.Native != id
	})
}

// Apart names a few of several sessions so that each can be asked for: by
// platform and id, or by key where another has both.
func Apart(got []Identity) []string {
	shared := map[string]int{}
	for _, i := range got {
		shared[i.Platform+":"+i.Native]++
	}
	var names []string
	for _, i := range got[:min(len(got), identityMost-1)] {
		name := i.Platform + ":" + i.Native
		if shared[name] > 1 {
			name = i.Key
		}
		names = append(names, name)
	}
	return names
}
