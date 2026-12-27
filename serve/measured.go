package serve

// What karl has measured, asked over the socket, and how much it holds.

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/the-vorrh/karl/measure"
)

// Book is what has been measured, as measure.DB keeps it.
type Book interface {
	// Slow returns up to limit of the slow ones since a time.
	Slow(ctx context.Context, since time.Time, limit int) (
		[]measure.Story, error)
	// Stats says how each operation and stage went over a period.
	Stats(ctx context.Context, from, to time.Time) ([]measure.Stat, error)
	// SizesAt returns each size as it was last taken before a time.
	SizesAt(ctx context.Context, at time.Time) (map[string]int64, error)
}

// Slow is the slow ones, or why there are none to give.
type Slow struct {
	Stories []measure.Story `json:"stories,omitempty"`
	Reason  string          `json:"reason,omitempty"`
}

// Stats is this week beside the last, and how much karl held at the end of
// each, or why that cannot be said.
type Stats struct {
	This []measure.Stat `json:"this,omitempty"`
	Last []measure.Stat `json:"last,omitempty"`
	// Size is what karl holds now, and Then what it held a week ago.
	Size   map[string]int64 `json:"size,omitempty"`
	Then   map[string]int64 `json:"then,omitempty"`
	Reason string           `json:"reason,omitempty"`
}

// week is the period stats compares.
const week = 7 * 24 * time.Hour

// unmeasured is why a server with no book has nothing to say.
const unmeasured = "karl is not measuring"

// slow answers with the slow ones of the last so many hours.
func (s *Server) slow(w http.ResponseWriter, r *http.Request) {
	if s.config.Book == nil {
		send(w, http.StatusNotFound, Slow{Reason: unmeasured})
		return
	}
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	since := s.now().Add(-time.Duration(max(hours, 0)) * time.Hour)
	stories, err := s.config.Book.Slow(r.Context(), since, limit)
	if err != nil {
		send(w, away, Slow{Reason: err.Error()})
		return
	}
	send(w, http.StatusOK, Slow{Stories: stories})
}

// stats answers with the last two weeks.
func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	if s.config.Book == nil {
		send(w, http.StatusNotFound, Stats{Reason: unmeasured})
		return
	}
	got, err := weeks(r.Context(), s.config.Book, s.now())
	if err != nil {
		send(w, away, Stats{Reason: err.Error()})
		return
	}
	send(w, http.StatusOK, got)
}

// weeks reads this week, the last, and the size karl was at each.
func weeks(ctx context.Context, book Book, now time.Time) (Stats, error) {
	var got Stats
	var errs [4]error
	// What is being measured now is stamped with its minute's start.
	end := now.Add(time.Minute)
	got.This, errs[0] = book.Stats(ctx, now.Add(-week), end)
	got.Last, errs[1] = book.Stats(ctx, now.Add(-2*week), now.Add(-week))
	got.Size, errs[2] = book.SizesAt(ctx, end)
	got.Then, errs[3] = book.SizesAt(ctx, now.Add(-week))
	return got, errors.Join(errs[:]...)
}

// Sizes says how much karl holds, by name: what the store counts, and the
// bytes and segments of the search index. It fails until karl has loaded.
func (s *Server) Sizes(ctx context.Context) (map[string]int64, error) {
	s.mu.Lock()
	count, bytes := s.state.parts.Sizes, s.state.parts.IndexBytes
	segments := s.state.parts.Segments
	s.mu.Unlock()
	if count == nil {
		return nil, errors.New("serve: not loaded yet")
	}
	sizes, err := count(ctx)
	if err != nil {
		return nil, err
	}
	if bytes != nil {
		sizes["bytes.search-index"] = bytes()
	}
	if segments != nil {
		sizes["search.segments"] = segments()
	}
	return sizes, nil
}

// Slow asks for the slow ones of the last so many hours.
func (c *Client) Slow(ctx context.Context, hours, limit int) (Slow, error) {
	var got Slow
	path := "/slow?hours=" + strconv.Itoa(hours) +
		"&limit=" + strconv.Itoa(limit)
	err := c.call(ctx, http.MethodGet, path, nil, &got)
	return got, err
}

// Stats asks for this week beside the last.
func (c *Client) Stats(ctx context.Context) (Stats, error) {
	var got Stats
	err := c.call(ctx, http.MethodGet, "/stats", nil, &got)
	return got, err
}
