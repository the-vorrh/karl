package serve

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture/cite"
)

const (
	// MaxRequest and MaxAnswer are the most bytes taken and given.
	MaxRequest = 64 << 10
	MaxAnswer  = 1 << 20
	// busiest is how many questions are worked on at once.
	busiest = 8
	// patience bounds asking the database whether it is there.
	patience = 2 * time.Second
)

// Karl is what a question can be answered from.
type Karl interface {
	Find(ctx context.Context, query string, span stream.Span, limit int) (
		recall.Answer, error)
	Over(ctx context.Context, span stream.Span, most int) (
		recall.Answer, error)
	Naming(ctx context.Context, asked recall.Asked, span stream.Span,
		limit int) (recall.Naming, error)
	Unreadable(ctx context.Context, span stream.Span) (recall.Gaps, error)
	Since(ctx context.Context, query string, after int64,
		span stream.Span, most int) (recall.News, error)
	NameOf(session string) string
	Mark(ctx context.Context, source string) (string, error)
	MoveMark(ctx context.Context, source, from, to string) (bool, error)
	Get(ctx context.Context, ids []int64) ([]store.Stored, error)
	Refs(ctx context.Context, prefix string, limit int) (
		[]store.Stored, error)
	Around(ctx context.Context, id int64, events int) (
		[]store.Stored, error)
	Cited(ctx context.Context, ref *cite.Ref) ([]store.Stored, error)
	Span(ctx context.Context, span stream.Span, limit int) (
		[]store.Stored, error)
	Latest(ctx context.Context, span stream.Span, limit int) (
		[]store.Stored, store.Tally, error)
	Nearest(ctx context.Context, at time.Time, span stream.Span) (
		before, after *store.Stored, err error)
	Names(ctx context.Context) ([]store.Named, error)
	Identify(ctx context.Context, asked string) ([]store.Identity, error)
}

// Given is an answer. With a receipt, it is something to be counted as given
// only once whoever asked has it, and says so by giving the receipt back.
type Given struct {
	Text, Receipt string
}

// Answerer answers a request, whose fields serve knows nothing of. as says
// how current karl is, for the answer to say when karl is behind.
type Answerer interface {
	Answer(ctx context.Context, karl Karl, request []byte, as Currency) (
		Given, error)
	// Received is told of a receipt given back.
	Received(ctx context.Context, karl Karl, receipt string) error
}

// Reply is what comes back over the socket: an answer, or why there is none.
type Reply struct {
	Answer string `json:"answer,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Receipt is to be given to Received once the answer has been handed
	// on, and is empty when nothing depends on that.
	Receipt string `json:"receipt,omitempty"`
	// As is how current karl was when it answered.
	As Currency `json:"as"`
}

// handler serves the two things that can be asked over the socket.
func (s *Server) handler() http.Handler {
	busy := make(chan struct{}, busiest)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter,
		_ *http.Request) {
		send(w, http.StatusOK, s.Status())
	})
	mux.HandleFunc("POST /update", s.update)
	mux.HandleFunc("POST /ask", func(w http.ResponseWriter,
		r *http.Request) {
		s.ask(w, r, busy)
	})
	mux.HandleFunc("POST /identify", s.identify)
	mux.HandleFunc("POST /received", s.received)
	mux.HandleFunc("GET /slow", s.slow)
	mux.HandleFunc("GET /stats", s.stats)
	return mux
}

// send writes a JSON body.
func send(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

// These carry who asks: harnessHeader for the measuring and the journal, and
// the session and its directory, escaped, for the journal alone.
const (
	harnessHeader = "Karl-Harness"
	sessionHeader = "Karl-Session"
	homeHeader    = "Karl-Home"
)

// ask takes one question through its wait, its work and its writing, each
// timed. A client that goes away ends the request's context, and so the
// work.
func (s *Server) ask(
	w http.ResponseWriter, r *http.Request, busy chan struct{},
) {
	ctx, m := measure.Begin(r.Context(), "serve.answer")
	var failed error
	defer m.End(&failed)
	measure.TagAlone(ctx, "harness",
		harness(r.Header.Get(harnessHeader)))
	began := s.now()
	request, code, err := read(w, r)
	if err != nil {
		failed = err
		reply := Reply{Reason: err.Error(), As: s.currency()}
		send(w, code, reply)
		s.jot(r, nil, reply, began)
		return
	}
	free, err := wait(ctx, busy)
	if failed = err; failed != nil {
		s.jot(r, request, Reply{Reason: "gave up waiting: " +
			failed.Error()}, began)
		return
	}
	defer free()
	reply := s.answered(ctx, w, request)
	if reply.Reason != "" {
		failed = errors.New(reply.Reason)
	}
	s.jot(r, request, reply, began)
}

// wait takes a place among the questions being worked on.
func wait(ctx context.Context, busy chan struct{}) (func(), error) {
	defer measure.Stage(ctx, "wait")()
	select {
	case busy <- struct{}{}:
		return func() { <-busy }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// answered works out the reply and writes it.
func (s *Server) answered(
	ctx context.Context, w http.ResponseWriter, request []byte,
) Reply {
	done := measure.Stage(ctx, "work")
	reply, code := s.work(ctx, request)
	done()
	measure.Add(ctx, "bytes", int64(len(reply.Answer)))
	defer measure.Stage(ctx, "write")()
	send(w, code, reply)
	return reply
}

// harness makes a client's name fit to divide times by: short, and of a
// few plain letters, since each new one makes rows of its own.
func harness(name string) string {
	plain := func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' ||
			strings.ContainsRune("-._", r) {
			return r
		}
		return '-'
	}
	name = strings.Map(plain, strings.ToLower(strings.TrimSpace(name)))
	return cmp.Or(name[:min(len(name), 32)], "unknown")
}

// read takes the request's bytes, up to the most there may be.
func read(w http.ResponseWriter, r *http.Request) ([]byte, int, error) {
	body := http.MaxBytesReader(w, r.Body, MaxRequest)
	request, err := io.ReadAll(body)
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &large):
		return nil, http.StatusRequestEntityTooLarge,
			errors.New("the request is over 65536 bytes")
	case err != nil:
		return nil, http.StatusBadRequest, err
	case !json.Valid(request):
		return nil, http.StatusBadRequest,
			errors.New("the request is not JSON")
	}
	return request, http.StatusOK, nil
}

// refusal is a reply with a reason and no answer.
func (s *Server) refusal(code int, reason string) (Reply, int) {
	return Reply{Reason: reason, As: s.currency()}, code
}

// away is the status and reason of a question the database cannot serve.
const away = http.StatusServiceUnavailable

// work answers one request, or says why it cannot.
func (s *Server) work(ctx context.Context, request []byte) (Reply, int) {
	s.mu.Lock()
	parts := s.state.parts
	s.mu.Unlock()
	if parts.Karl == nil {
		return s.refusal(http.StatusServiceUnavailable,
			"karl is still loading its index; ask again shortly")
	}
	// An answerer may put a failure into words rather than give an error,
	// so the database is asked for first, each time. It costs one small
	// read.
	if !s.answers(ctx, parts) {

		return s.refusal(away, s.unanswered())
	}
	as := s.currency()
	answer, err := s.config.Answerer.Answer(ctx, parts.Karl, request, as)
	switch {
	case err != nil && !s.answers(ctx, parts):
		return s.refusal(away, s.unanswered())
	case err != nil:
		return s.refusal(http.StatusInternalServerError, err.Error())
	case len(answer.Text) > MaxAnswer:
		return s.refusal(http.StatusInternalServerError,
			"the answer is over a megabyte; ask for less")

	}
	return Reply{Answer: s.concerns(answer.Text), Receipt: answer.Receipt,
		As: as}, http.StatusOK
}

// unanswered is what to do about a database that did not answer, from what
// it last said.
func (s *Server) unanswered() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return advised("database", s.state.trouble["database"])
}

// answers asks the database whether it is there, and notes what it says.
func (s *Server) answers(ctx context.Context, parts Parts) bool {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	err := parts.Ping(ctx)
	if !errors.Is(err, context.Canceled) {
		s.note("database", err)
	}
	return err == nil
}
