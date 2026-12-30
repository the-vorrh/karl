package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/store"
)

// identifyAsk is one typed identify question over the socket.
type identifyAsk struct {
	Asked string `json:"asked"`
}

// identifyReply is the session identities Karl found, or why it could not
// answer.
type identifyReply struct {
	Identities []store.Identity `json:"identities"`
	Reason     string           `json:"reason,omitempty"`
}

// Identify asks the karl serving in the folder which sessions asked can
// mean. It is the read-only session lookup behind whomst and other narrow
// readers: no events are read and no history is written.
func (c *Client) Identify(
	ctx context.Context, asked string,
) ([]store.Identity, error) {
	body := []byte(`{"asked":` + strconv.Quote(asked) + `}`)
	var reply identifyReply
	err := c.call(
		ctx, http.MethodPost, "/identify", body, &reply,
	)
	if err != nil {
		return nil, err
	}
	if reply.Reason != "" {
		return nil, errors.New(reply.Reason)
	}
	return reply.Identities, nil
}

// identify answers one typed session lookup over the socket.
func (s *Server) identify(w http.ResponseWriter, r *http.Request) {
	ctx, m := measure.Begin(r.Context(), "serve.identify")
	var failed error
	defer m.End(&failed)
	body, code, err := read(w, r)
	if err != nil {
		failed = err
		send(w, code, identifyReply{Reason: err.Error()})
		return
	}
	var asked identifyAsk
	if err := json.Unmarshal(body, &asked); err != nil {
		failed = err
		send(w, http.StatusBadRequest, identifyReply{
			Reason: "the request is not an identify request"})
		return
	}
	s.mu.Lock()
	parts := s.state.parts
	s.mu.Unlock()
	if parts.Karl == nil {
		reason := "karl is still loading its index; ask again shortly"
		failed = errors.New(reason)
		send(w, http.StatusServiceUnavailable,
			identifyReply{Reason: reason})
		return
	}
	if !s.answers(ctx, parts) {
		reason := s.unanswered()
		failed = errors.New(reason)
		send(w, http.StatusServiceUnavailable,
			identifyReply{Reason: reason})
		return
	}
	got, err := parts.Karl.Identify(ctx, asked.Asked)
	if err != nil {
		failed = err
		send(w, http.StatusInternalServerError,
			identifyReply{Reason: err.Error()})
		return
	}
	send(w, http.StatusOK, identifyReply{Identities: got})
}
