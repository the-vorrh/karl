package serve

// Looking now, when asked: karl is woken from its wait between passes, and
// whoever asked waits for a pass begun since to leave nothing waiting.

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/the-vorrh/karl/collect"
)

// Came is what a look brought in, and what is wrong.
type Came struct {
	// Sessions are those stored, and Events the new events in them.
	Sessions int `json:"sessions"`
	Events   int `json:"events"`
	// Failed are the sources that cannot be read, and Trouble what else
	// is wrong.
	Failed  []Failure `json:"failed,omitempty"`
	Trouble []string  `json:"trouble,omitempty"`
}

// passes counts the passes and what they stored, since karl started.
type passes struct {
	begun, ended int64
	came         Came
	// over is closed, and made again, as each pass ends.
	over chan struct{}
}

// less is what came after an earlier count.
func (now Came) less(before Came) Came {
	return Came{Sessions: now.Sessions - before.Sessions,
		Events: now.Events - before.Events}
}

// beginPass counts a pass as begun, and gives its number.
func (s *Server) beginPass() (n int64) {
	s.change(func(st *state) {
		st.passes.begun++
		n = st.passes.begun
	})
	return n
}

// endPass says that a pass left nothing waiting, or could not go on.
func (s *Server) endPass(n int64) {
	s.change(func(st *state) {
		st.passes.ended = n
		close(st.passes.over)
		st.passes.over = make(chan struct{})
	})
}

// brought adds what a run stored.
func (s *Server) brought(report collect.Report) {
	s.change(func(st *state) {
		came := &st.passes.came
		came.Sessions += report.Stored
		came.Events += report.Added
	})
}

// counted ends a pass, unless it stopped only to list again.
func (s *Server) counted(n int64, more *bool) {
	if !*more {
		s.endPass(n)
	}
}

// idle waits between passes, unless someone asks for a look.
func (s *Server) idle(ctx context.Context, d time.Duration) {
	waking, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-s.looks:
			cancel()
		case <-waking.Done():
		}
	}()
	s.sleep(waking, d)
	cancel()
	<-done
}

// errStopping says karl stopped before it had looked.
var errStopping = errors.New("serve: karl is stopping")

// Update has karl look at once, and waits until what it finds is stored and
// can be searched, or until a look cannot go on.
func (s *Server) Update(ctx context.Context) (Came, error) {
	s.mu.Lock()
	before, want := s.state.passes.came, s.state.passes.begun+1
	s.mu.Unlock()
	select {
	case s.looks <- struct{}{}:
	default:
		// A look is asked for already.
	}
	if err := s.awaited(ctx, want); err != nil {
		return Came{}, err
	}
	status := s.Status()
	s.mu.Lock()
	got := s.state.passes.came.less(before)
	s.mu.Unlock()
	got.Failed, got.Trouble = status.Failures, status.Trouble
	return got, nil
}

// awaited waits for the pass of a number to end.
func (s *Server) awaited(ctx context.Context, want int64) error {
	for {
		s.mu.Lock()
		ended, over := s.state.passes.ended, s.state.passes.over
		s.mu.Unlock()
		if ended >= want {
			return nil
		}
		select {
		case <-over:
		case <-ctx.Done():
			return ctx.Err()
		case <-s.done:
			return errStopping
		}
	}
}

// looked is the reply to a request to look.
type looked struct {
	Came
	Reason string `json:"reason,omitempty"`
}

// update serves a request to look now.
func (s *Server) update(w http.ResponseWriter, r *http.Request) {
	came, err := s.Update(r.Context())
	// A request ends when karl stops, or when whoever asked has gone and
	// will read no reason.
	if errors.Is(err, context.Canceled) {
		err = errStopping
	}
	if err != nil {
		send(w, away, looked{Reason: err.Error()})
		return
	}
	send(w, http.StatusOK, looked{Came: came})
}

// Update has karl look now, and says what came once it is in.
func (c *Client) Update(ctx context.Context) (Came, error) {
	var got looked
	err := c.call(ctx, http.MethodPost, "/update", nil, &got)
	if err == nil && got.Reason != "" {
		err = errors.New(got.Reason)
	}
	return got.Came, err
}
