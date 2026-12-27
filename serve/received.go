package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

// receiptMost is the longest receipt taken, in bytes.
const receiptMost = 4 << 10

// received takes a receipt back, from an asker that has handed on what came
// with it.
func (s *Server) received(w http.ResponseWriter, r *http.Request) {
	var receipt string
	body := http.MaxBytesReader(w, r.Body, receiptMost)
	if err := json.NewDecoder(body).Decode(&receipt); err != nil {
		reply, code := s.refusal(http.StatusBadRequest,
			"the receipt cannot be read")
		send(w, code, reply)
		return
	}
	s.mu.Lock()
	parts := s.state.parts
	s.mu.Unlock()
	if parts.Karl == nil {
		reply, code := s.refusal(away, "karl is still loading")
		send(w, code, reply)
		return
	}
	err := s.config.Answerer.Received(r.Context(), parts.Karl, receipt)
	if err != nil {
		reply, code := s.refusal(http.StatusInternalServerError,
			err.Error())
		send(w, code, reply)
		return
	}
	send(w, http.StatusOK, Reply{As: s.currency()})
}

// Received gives karl back the receipt of an answer that has been handed on.
// Until it has, karl may give the same again. It does nothing without one.
func (c *Client) Received(ctx context.Context, receipt string) error {
	if receipt == "" {
		return nil
	}
	body, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	var reply Reply
	err = c.call(ctx, http.MethodPost, "/received", body, &reply)
	if err == nil && reply.Reason != "" {
		err = errors.New(reply.Reason)
	}
	return err
}
