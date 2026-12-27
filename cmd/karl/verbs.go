package main

// The verbs that ask a running karl.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/the-vorrh/karl/internal/client"
	"github.com/the-vorrh/karl/internal/shim"
	"github.com/the-vorrh/karl/internal/show"
	"github.com/the-vorrh/karl/journal"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/tool"
	"github.com/the-vorrh/puzzlemouth/pzm"
	"github.com/the-vorrh/puzzlemouth/verb"
)

// command is how the command line says who asks.
const command = "cli"

// verbs are the means of the verbs that ask and export.
type verbs struct {
	dial client.Dial
	get  func(pzm.Call) settings
	// open opens the database, and errs is the error stream.
	open opener
	errs io.Writer
	// wakes opens it for wake.
	wakes waker
	// session is the one it is run in, when the harness says.
	session string
}

// The flags the verbs share.
var (
	dirFlag = pzm.Value("dir", verb.NoShort,
		"karl's folder, when not the config's")
	ofFlag = pzm.List("of", verb.NoShort,
		"only these names or session ids")
	fromFlag = pzm.Value("from", verb.NoShort, "a day, month, year or time")
	toFlag   = pzm.Value("to", verb.NoShort, "the same, to its end")
	allFlag  = pzm.Switch("all", verb.NoShort,
		"subagents, every kind of event and field")
	lookupsFlag = pzm.Switch("lookups", verb.NoShort,
		"also the searches of history that are left out")
)

// declare adds the verbs.
func (v verbs) declare(t *pzm.Tool) {
	v.asking(t)
	v.telling(t)
	v.giving(t)
	v.updating(t)
	v.waking(t)
	v.mailing(t)
}

// updating adds update.
func (v verbs) updating(t *pzm.Tool) {
	writes := verb.NewFacts(verb.WritesTo("karl's database"),
		verb.LeavesAlone, verb.ThisMachine, verb.NoOne, verb.Light)
	t.Declare(pzm.NewCommand("update", "brings karl up to date now",
		updatePage, "Example_update", writes, v.update).
		WithArguments().WithFlags(dirFlag))
}

// update is karl update.
func (v verbs) update(call pzm.Call) error {
	dir, err := v.folder(call)
	if err != nil {
		return err
	}
	if call.DryRun() {
		_, err := fmt.Fprintf(call.Out(), "would have karl in %s look "+
			"now\n", dir)
		return err
	}
	karl := v.dial(dir, command)
	came, err := karl.Update(context.Background())
	if err != nil {
		return absent(err)
	}
	return show.Came(call.Out(), came)
}

// giving adds export.
func (v verbs) giving(t *pzm.Tool) {
	writes := verb.NewFacts(verb.WritesTo("the file --into names, made "+
		"new"), verb.LeavesAlone, verb.ThisMachine, verb.NoOne,
		verb.FullCPU)
	t.Declare(pzm.NewCommand("export", "writes karl as a ChatGPT export",
		exportPage, "Example_export", writes, v.export).
		WithArguments().WithFlags(ofFlag, fromFlag, toFlag,
		pzm.Switch("all", verb.NoShort, "subagents too, and theirs"),
		pzm.List("session", verb.NoShort, "only these session ids"),
		pzm.Value("into", verb.NoShort, "a file to make and write")))
}

// asking adds find, pull and file.
func (v verbs) asking(t *pzm.Tool) {
	by := pzm.Value("by", verb.NoShort, "person or agent")
	around := pzm.Value("around", verb.NoShort, "events either side")
	topic := pzm.Value("topic", verb.NoShort,
		"1 for the talk it is part of, more for wider")
	only := pzm.Value("tool", verb.NoShort, "only this tool's calls")
	t.Declare(pzm.NewCommand("find", "finds what was said or done",
		findPage, "Example_find", quiet, v.find).
		WithArguments(pzm.Rest("WORDS").Optional()).
		WithFlags(dirFlag, ofFlag, fromFlag, toFlag, allFlag, by,
			lookupsFlag))
	t.Declare(pzm.NewCommand("pull", "gives one thing whole, by its cite",
		pullPage, "Example_pull", quiet, v.pull).
		WithArguments(pzm.Word("CITE")).
		WithFlags(dirFlag, allFlag, around, topic))
	t.Declare(pzm.NewCommand("file", "finds the calls that named a file",
		filePage, "Example_file", quiet, v.file).
		WithArguments(pzm.Word("PATH")).
		WithFlags(dirFlag, ofFlag, fromFlag, toFlag, allFlag, only,
			lookupsFlag))
}

// telling adds state, slow, stats, journal and mcp.
func (v verbs) telling(t *pzm.Tool) {
	hours := pzm.Value("hours", verb.NoShort, "how far back, or 24")
	limit := pzm.Value("limit", verb.NoShort, "how many, or 10")
	waits := verb.NewFacts(verb.WritesNothing, verb.LeavesAlone,
		verb.ThisMachine, verb.Prompt, verb.Light)
	t.Declare(pzm.NewCommand("state", "says how far behind karl is",
		statePage, "Example_state", quiet, v.state).
		WithArguments().WithFlags(dirFlag))
	t.Declare(pzm.NewCommand("slow", "shows what was slowest, by stage",
		slowPage, "Example_slow", quiet, v.slow).
		WithArguments().WithFlags(dirFlag, hours, limit))
	t.Declare(pzm.NewCommand("stats", "shows this week beside last",
		statsPage, "Example_stats", quiet, v.stats).
		WithArguments().WithFlags(dirFlag, pzm.Switch("stages",
		verb.NoShort, "the stages of each operation too")))
	t.Declare(pzm.NewCommand("journal", "shows what was asked and answered",
		journalPage, "Example_journal", quiet, v.journal).
		WithArguments().WithFlags(dirFlag, hours, limit,
		pzm.Value("of", verb.NoShort,
			"only one asker: a home, a session or a harness"),
		pzm.Switch("answers", verb.NoShort,
			"each answer whole, as it was given")))
	t.Declare(pzm.NewCommand("mcp", "serves a harness the karl tool",
		mcpPage, "Example_mcp", waits, v.mcp).
		WithArguments().WithFlags(dirFlag))
}

// folder is karl's folder: the flag's, or else the config's.
func (v verbs) folder(call pzm.Call) (string, error) {
	if dir := call.Value("dir"); dir != "" {
		return dir, nil
	}
	if dir := v.get(call).Dir; dir != "" {
		return dir, nil
	}
	return "", errors.New("no folder: give --dir, or set dir in " + file)
}

// client is a client of the karl asked for.
func (v verbs) client(call pzm.Call) (client.Karl, error) {
	dir, err := v.folder(call)
	if err != nil {
		return nil, err
	}
	return v.dial(dir, command), nil
}

// absent says what to do when nothing answers.
func absent(err error) error {
	if errors.Is(err, serve.ErrNotRunning) {
		return fmt.Errorf("%w. start it with: karl start", err)
	}
	return err
}

// ask puts a request to karl and writes the answer.
func (v verbs) ask(call pzm.Call, asked tool.Request) error {
	karl, err := v.client(call)
	if err != nil {
		return err
	}
	request, err := json.Marshal(asked)
	if err != nil {
		return err
	}
	reply, err := karl.Ask(context.Background(), request)
	switch {
	case err != nil:
		return absent(err)
	case reply.Reason != "":
		return errors.New(reply.Reason)
	}
	if _, err = fmt.Fprintln(call.Out(), reply.Answer); err != nil {
		return err
	}
	if reply.Receipt == "" {
		return nil
	}
	err = karl.Received(context.Background(), reply.Receipt)
	if err != nil {
		return fmt.Errorf("karl was not told that this came, so it "+
			"will come again: %w", err)
	}
	return nil
}

// find is karl find.
func (v verbs) find(call pzm.Call) error {
	return v.ask(call, tool.Request{
		Find: strings.Join(call.Words("WORDS"), " "),
		Who:  call.List("of"), By: call.Value("by"),
		From: call.Value("from"), To: call.Value("to"),
		All: call.On("all"), Lookups: call.On("lookups")})
}

// pull is karl pull.
func (v verbs) pull(call pzm.Call) error {
	around, err := number(call, "around", 0)
	if err != nil {
		return err
	}
	topic, err := number(call, "topic", 0)
	if err != nil {
		return err
	}
	return v.ask(call, tool.Request{Pull: call.Words("CITE")[0],
		Around: around, Topic: topic, All: call.On("all")})
}

// file is karl file.
func (v verbs) file(call pzm.Call) error {
	return v.ask(call, tool.Request{File: call.Words("PATH")[0],
		Tool: call.Value("tool"), Who: call.List("of"),
		From: call.Value("from"), To: call.Value("to"),
		All: call.On("all"), Lookups: call.On("lookups")})
}

// number is a flag's whole number, or usual when it is not given.
func number(call pzm.Call, name string, usual int) (int, error) {
	if !call.Given(name) {
		return usual, nil
	}
	n, err := strconv.Atoi(call.Value(name))
	if err != nil || n < 0 {
		return 0, fmt.Errorf("--%s takes a whole number", name)
	}
	return n, nil
}

// state is karl state.
func (v verbs) state(call pzm.Call) error {
	karl, err := v.client(call)
	if err != nil {
		return err
	}
	status, err := karl.Status(context.Background())
	if err != nil {
		return absent(err)
	}
	if err := show.State(call.Out(), status, time.Local); err != nil {
		return err
	}
	if status.Sentinels.Tripped() {
		return errTripped
	}
	return nil
}

// errTripped ends state badly, so that what runs it can tell.
var errTripped = errors.New("a sentinel is tripped: see the lines above")

// slow is karl slow.
func (v verbs) slow(call pzm.Call) error {
	hours, one := number(call, "hours", 24)
	limit, two := number(call, "limit", 10)
	karl, err := v.client(call)
	if err := errors.Join(one, two, err); err != nil {
		return err
	}
	got, err := karl.Slow(context.Background(), hours, limit)
	switch {
	case err != nil:
		return absent(err)
	case got.Reason != "":
		return errors.New(got.Reason)
	}
	return show.Slow(call.Out(), got.Stories, hours, time.Local)
}

// journal is karl journal. It reads the files, so it works when karl does
// not.
func (v verbs) journal(call pzm.Call) error {
	hours, one := number(call, "hours", 24)
	limit, two := number(call, "limit", 10)
	dir, err := v.folder(call)
	if err := errors.Join(one, two, err); err != nil {
		return err
	}
	of := call.Value("of")
	keep := func(e journal.Entry) bool { return of == "" || e.By(of) }
	since := time.Now().Add(-time.Duration(hours) * time.Hour)
	got, err := journal.Read(dir, since, limit, keep)
	if err != nil {
		return err
	}
	return show.Journal(call.Out(), got, hours, call.On("answers"),
		time.Local)
}

// stats is karl stats.
func (v verbs) stats(call pzm.Call) error {
	karl, err := v.client(call)
	if err != nil {
		return err
	}
	got, err := karl.Stats(context.Background())
	switch {
	case err != nil:
		return absent(err)
	case got.Reason != "":
		return errors.New(got.Reason)
	}
	return show.Stats(call.Out(), got, call.On("stages"))
}

// mcp is karl mcp. It starts whether or not karl does, and with no folder
// it says so to whatever asks.
func (v verbs) mcp(call pzm.Call) error {
	return shim.Run(context.Background(), call.In(), call.Out(),
		version(), v.dialling(v.folder(call)))
}

// dialling makes what the shim asks: a client of the karl in dir, or what
// says why there is no dir.
func (v verbs) dialling(dir string, why error) shim.Dial {
	return func(harness string) shim.Asker {
		if why != nil {
			return refusing{why}
		}
		return v.dial(dir, harness)
	}
}

// version is the commit karl was built from, as far as it was told.
func version() string {
	if build == "" {
		return "dev"
	}
	return build
}

// refusing answers every request with why karl cannot be reached.
type refusing struct{ why error }

// Ask gives the reason.
func (r refusing) Ask(context.Context, []byte) (serve.Reply, error) {
	return serve.Reply{Reason: r.why.Error()}, nil
}

// Received has nothing to be told of, since nothing was given.
func (refusing) Received(context.Context, string) error { return nil }
