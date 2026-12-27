package serve

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/the-vorrh/karl/journal"
)

// askerMost is the most of a session's id or directory that is written.
const askerMost = 1024

// escaped makes a value fit to be a header.
func escaped(value string) string { return url.PathEscape(value) }

// asker reads such a header, cut to a length.
func asker(r *http.Request, name string) string {
	value, _ := url.PathUnescape(r.Header.Get(name))
	return value[:min(len(value), askerMost)]
}

// jot writes a question in the journal, whole, with who asked it and what
// they were told: an answer that misleads can be found only by its words.
func (s *Server) jot(
	r *http.Request, request []byte, reply Reply, began time.Time,
) {
	if s.config.Journal == nil {
		return
	}
	took := s.now().Sub(began)
	all := []slog.Attr{
		slog.String(journal.Harness,
			harness(r.Header.Get(harnessHeader))),
		slog.String(journal.Session, asker(r, sessionHeader)),
		slog.String(journal.From, asker(r, homeHeader)),
		slog.Float64(journal.Took,
			float64(took.Microseconds())/1000),
	}
	if request != nil {
		all = append(all, slog.Any(journal.Request,
			json.RawMessage(request)))
	}
	if reply.Reason != "" {
		all = append(all, slog.String(journal.Reason, reply.Reason))
	} else {
		all = append(all, slog.String(journal.Answer, reply.Answer))
	}
	// The question's own context may have ended, and it is written still.
	s.config.Journal.LogAttrs(r.Context(), slog.LevelInfo,
		journal.Asked, all...)
}
