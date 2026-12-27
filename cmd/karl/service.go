package main

// The service: serve's server, under puzzlemouth's daemon, measured.

import (
	"context"
	"errors"
	"log/slog"
	"runtime"
	"time"

	"github.com/the-vorrh/karl/internal/answer"
	"github.com/the-vorrh/karl/internal/meter"
	"github.com/the-vorrh/karl/journal"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/tool"
	"github.com/the-vorrh/puzzlemouth/daemon"
)

// tickEvery is how often what is measured is looked at for writing.
const tickEvery = 10 * time.Second

// service is what the daemon's hooks start and stop.
type service struct {
	set    settings
	meter  *meter.Meter
	server *serve.Server
	ticker *time.Ticker
	// book is the journal.
	book *journal.Book
}

// start begins measuring and serving. The database need not be up.
func (s *service) start(ctx context.Context, rt daemon.Runtime) error {
	if err := s.set.missing(); err != nil {
		return err
	}
	config := s.set.serve()
	// What the service says goes to the journal as well, since its own log
	// is held in memory and ends with it.
	s.book = journal.Open(s.set.Dir, time.Now)
	written := s.book.Handler()
	config.Logger = slog.New(written)
	if own := rt.Logger(); own != nil {
		config.Logger = slog.New(
			slog.NewMultiHandler(own.Handler(), written))
	}
	config.Journal, config.Book = slog.New(written), s.meter
	config.Answerer = answer.Answerer{
		Zone: time.Local, Person: s.set.Person, Desk: &tool.Desk{}}
	server, err := serve.New(config)
	if err != nil {
		return err
	}
	s.ticker = time.NewTicker(tickEvery)
	gatherer, err := s.meter.Start(rt.Metrics(), s.ticker.C,
		server.Sizes, measure.Disk(s.set.Dir), memory)
	if err == nil {
		err = server.Start(measure.With(ctx, gatherer))
	}
	if err != nil {
		s.meter.Stop()
		s.ticker.Stop()
		return err
	}
	s.server = server
	return nil
}

// stop ends the serving, and then the gathering.
func (s *service) stop(ctx context.Context, _ daemon.Runtime) error {
	err := s.server.Stop(ctx)
	s.meter.Stop()
	s.ticker.Stop()
	slog.New(s.book.Handler()).Info("karl has stopped")
	return errors.Join(err, s.book.Close())
}

// memory is how much of it karl has in use, the search index for the most
// part.
func memory(context.Context) (map[string]int64, error) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	// #nosec G115 -- a heap is far smaller than 2^63 bytes
	return map[string]int64{"memory.heap": int64(m.HeapInuse)}, nil
}
