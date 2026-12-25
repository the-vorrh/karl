package main

import (
	"io"
	"slices"
	"strings"

	"github.com/janearc/karl/internal/client"
	"github.com/janearc/karl/internal/meter"
	"github.com/janearc/puzzlemouth/daemon"
	"github.com/janearc/puzzlemouth/pzm"
	"github.com/janearc/puzzlemouth/verb"
)

// world is what the tool is built from, which tests replace.
type world struct {
	// set is what was read as karl started, for the service.
	set settings
	// dial makes a client of a karl.
	dial client.Dial
	// meter keeps what the service measures.
	meter *meter.Meter
	// open opens the database, and errs is the error stream.
	open opener
	errs io.Writer
	// vault opens it to back up and restore.
	vault vaults
	// wakes opens it for wake.
	wakes waker
}

// quiet is what a verb that only reads does to the machine.
var quiet = verb.NewFacts(verb.WritesNothing, verb.LeavesAlone,
	verb.ThisMachine, verb.NoOne, verb.Light)

// tool declares karl.
func (w *world) tool() *pzm.Tool {
	t := pzm.New("karl", "what agents here said and did, to be asked",
		pzm.Build(build), pzm.Built(built), pzm.Who(who),
		pzm.Sessions(sids))
	get := pzm.Configure(t, defaults)
	s := &service{set: w.set, meter: w.meter}
	daemon.New(w.set.port()).WithReporter(w.meter).
		WithHook(s.start, s.stop).Declare(t)
	v := verbs{dial: w.dial, get: get, open: w.open, errs: w.errs,
		wakes: w.wakes}
	v.declare(t)
	keeping{get: get, open: w.vault}.declare(t)
	return t
}

// ordered writes names in order, so that a refusal reads the same each time.
func ordered(names []string) string {
	slices.Sort(names)
	return strings.Join(names, ", ")
}
