package main

// karl wake gives an agent coming back the page of where it left off. Like
// an export it reads the database itself, so it has an answer when the
// service does not.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"path/filepath"
	"strings"
	"time"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/wake"
	"github.com/the-vorrh/puzzlemouth/pzm"
	"github.com/the-vorrh/puzzlemouth/verb"
)

// catchUp bounds the wait for karl to read what was just said. A harness
// gives a hook a minute.
const catchUp = 25 * time.Second

// waker opens the store the page is made from, and returns what closes it.
type waker func(context.Context, string) (wake.Store, func(), error)

// openWaking opens karl's database.
func openWaking(
	ctx context.Context, url string,
) (wake.Store, func(), error) {
	s, err := store.Open(ctx, url)
	if err != nil {
		return nil, nil, err
	}
	return s, s.Close, nil
}

// waking adds wake.
func (v verbs) waking(t *pzm.Tool) {
	writes := verb.NewFacts(verb.WritesTo("karl's database"),
		verb.LeavesAlone, verb.ThisMachine, verb.NoOne, verb.Light)
	t.Declare(pzm.NewCommand("wake", "says where an agent left off",
		wakePage, "Example_wake", writes, v.wake).
		WithArguments().WithFlags(dirFlag,
		pzm.List("home", verb.NoShort,
			"the agent's directory, then any it had before"),
		pzm.Switch("hook", verb.NoShort,
			"read a SessionStart hook's words on standard input")))
}

// starting is what a harness tells a SessionStart hook.
type starting struct {
	Session    string `json:"session_id"`
	Transcript string `json:"transcript_path"`
	Source     string `json:"source"`
}

// project is how Claude Code names a directory: every character that is not
// a letter or a digit is a dash.
func project(dir string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z',
			r >= '0' && r <= '9':
			return r
		}
		return '-'
	}, dir)
}

// homes are the projects of directories, or of the one it is run in.
func homes(dirs []string) ([]string, error) {
	if len(dirs) == 0 {
		dirs = []string{"."}
	}
	var got []string
	for _, dir := range dirs {
		dir, err := filepath.Abs(dir)
		if err != nil {
			return nil, err
		}
		got = append(got, project(dir))
	}
	return got, nil
}

// wake is karl wake. As a hook it always ends well and says what went wrong
// on the page, since a hook that fails shows the agent nothing.
func (v verbs) wake(call pzm.Call) error {
	ask := wake.Ask{Person: v.get(call).Person, Zone: time.Local}
	given := call.List("home")
	var err error
	if ask.Projects, err = homes(given); err != nil {
		return err
	}
	if !call.On("hook") {
		return v.woken(call, ask)
	}
	var said starting
	err = json.NewDecoder(call.In()).Decode(&said)
	switch {
	case err != nil:
		err = fmt.Errorf("the hook's words: %w", err)
	case said.Transcript == "" && len(given) == 0:
		err = errors.New("the hook named no transcript")
	case said.Source == "resume":
		// It has its conversation already.
		return nil
	default:
		ask.Session, ask.Same = said.Session, said.Source == "compact"
		if len(given) == 0 {
			ask.Projects = []string{
				filepath.Base(filepath.Dir(said.Transcript))}
		}
		err = v.woken(call, ask)
	}
	if err != nil {
		_, err = fmt.Fprintf(call.Out(),
			"karl cannot say where you left off: %v\n", err)
	}
	return err
}

// woken has karl catch up, and writes the page.
func (v verbs) woken(call pzm.Call, ask wake.Ask) error {
	url := v.get(call).Database
	if url == "" {
		return errors.New("set database in " + file)
	}
	var late error
	if !call.DryRun() {
		late = v.caughtUp(call)
	}
	ctx := context.Background()
	held, done, err := v.wakes(ctx, url)
	if err != nil {
		return err
	}
	defer done()
	page, err := wake.Page(ctx, held, ask)
	if err != nil {
		return err
	}
	if late != nil {
		page += fmt.Sprintf(
			"\nthis may miss the latest: %v\n", late)
	}
	_, err = io.WriteString(call.Out(), page)
	return err
}

// caughtUp has a running karl read what is new, and says why it did not.
func (v verbs) caughtUp(call pzm.Call) error {
	karl, err := v.client(call)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), catchUp)
	defer cancel()
	came, err := karl.Update(ctx)
	if err != nil {
		return absent(err)
	}
	if len(came.Trouble) > 0 {
		return errors.New(strings.Join(came.Trouble, "; "))
	}
	return nil
}
