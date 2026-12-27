// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/the-vorrh/karl/export"
	"github.com/the-vorrh/puzzlemouth/pzm"
	"go.uber.org/mock/gomock"
)

// TestDeclarations holds the tool to what puzzlemouth asks of one, the
// export's keeping to its share among them.
//
//	tests: world.tool, pace
//	behaviour: declares verbs, examples and a paced export pzm accepts
//	ft:id=karl.cmd.declarations
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=env;temp-files
//	ft:objective=none
//	ft:no-antitest=census
//	added: 2026-12-23
func TestDeclarations(t *testing.T) {
	// The check counts the CPU of children reaped meanwhile, so Postgres
	// must have started first.
	<-serving
	home := t.TempDir()
	config := filepath.Join(home, ".config", "karl", "config")
	err := os.MkdirAll(filepath.Dir(config), 0o700)
	if err == nil {
		err = os.WriteFile(config, []byte("database made\n"), 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	public, private := keyFiles(t)
	err = os.WriteFile(config, []byte("database made\nbackup-key "+
		public+"\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	w := newWorld(defaults(), dial)
	w.vault = func(context.Context, string) (vault, func(), error) {
		return &fake{events: events}, func() {}, nil
	}
	held := withSessions(gomock.NewController(t), sessions, 300)
	w.open = func(context.Context, string) (export.Store, func(), error) {
		return held, func() {}, nil
	}
	w.errs = io.Discard
	work := append(workloads(t, events, public, private),
		pzm.NewCPUWorkload("export").WithStreams(nil, io.Discard))
	if err := w.tool().Examples(os.DirFS("."), work...); err != nil {
		t.Fatal(err)
	}
}
