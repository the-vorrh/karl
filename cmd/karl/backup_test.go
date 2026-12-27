// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"iter"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"filippo.io/age"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/puzzlemouth/pzm"
)

// fake is a vault of made events, which keeps what is restored into it.
type fake struct {
	events int
	lost   bool
	// bulk is how many bytes of noise a mark adds, so as to weigh.
	bulk int
	fail error
	shut error
	got  int
}

// Dump shows one session and its events.
func (f *fake) Dump(
	_ context.Context, visit func(store.Row) error,
) error {
	err := visit(&store.SessionRow{ID: 1, Key: []byte("claude:made")})
	data := []byte(strings.Repeat("made up words ", 20))
	at := time.Unix(1, 0).UTC()
	for i := range f.events {
		if err != nil {
			return err
		}
		e := &store.EventRow{ID: int64(i + 1), Ref: []byte("made"),
			At: &at, Data: data, Lost: f.lost && i == 0,
			Places: []store.PlaceRow{{Session: 1, Position: int64(i)}}}
		if i%500 == 0 {
			e.Starts = &store.BlockRow{Session: 1}
		}
		err = visit(e)
	}
	if f.bulk > 0 && err == nil {
		noise := make([]byte, f.bulk)
		_, _ = rand.NewChaCha8([32]byte{}).Read(noise)
		err = visit(&store.EventRow{ID: 1 << 30, Ref: []byte("made"),
			Data:   noise,
			Places: []store.PlaceRow{{Session: 1}}})
	}
	return errors.Join(err, f.fail)
}

// Load takes every row.
func (f *fake) Load(
	_ context.Context, rows iter.Seq2[store.Row, error],
) (store.Loaded, error) {
	for _, err := range rows {
		if err != nil {
			return store.Loaded{}, err
		}
		f.got++
	}
	return store.Loaded{}, f.fail
}

// keyFiles is a new pair of age's: the public key, and the private one.
func keyFiles(t *testing.T) (public, private string) {
	t.Helper()
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return id.Recipient().String(), id.String() + "\n"
}

// vaulted runs karl on a fake vault with a config and an input, and gives
// its status, what it said and what it said was wrong.
func vaulted(
	t *testing.T, f *fake, config, input string, args ...string,
) (int, string, string) {
	t.Helper()
	return vaultedOn(t, f, config, strings.NewReader(input), args...)
}

// vaultedOn is vaulted with the input as a reader.
func vaultedOn(
	t *testing.T, f *fake, config string, input io.Reader, args ...string,
) (int, string, string) {
	t.Helper()
	w := newWorld(defaults(), dial)
	w.vault = func(context.Context, string) (vault, func(), error) {
		return f, func() {}, f.shut
	}
	var out, wrong strings.Builder
	in := pzm.NewInvocation(input, &out, &wrong).
		WithConfig(fstest.MapFS{
			"karl/config": {Data: []byte(config)}})
	code := w.tool().Invoke(args, in)
	return code, out.String(), wrong.String()
}

// TestBackedUpCheckedAndRestored makes a backup, checks it and restores it,
// with the private key on the input and in a file.
//
//	tests: keeping.backup, keeping.check, keeping.restore
//	behaviour: what is backed up is checked and restored with its key
//	ft:id=karl.cmd.backup.through
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=TestABackupThatCannotBeMadeSaysWhy
//	added: 2026-12-23
func TestBackedUpCheckedAndRestored(t *testing.T) {
	t.Parallel()
	public, private := keyFiles(t)
	config := "database made\nbackup-key " + public + "\n"
	dir := t.TempDir()
	into := filepath.Join(dir, "karl.backup")
	f := &fake{events: 700, lost: true}
	code, said, wrong := vaulted(t, f, config, "", "backup", "--into", into)
	if code != 0 || !strings.Contains(said, "1 sessions, 700 events") ||
		!strings.Contains(said, "1 events could not be read") ||
		!strings.Contains(said, "encrypted to the 1 backup-key") {
		t.Fatal(code, said, wrong)
	}
	info, err := os.Stat(into)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(info, err)
	}
	if _, err := os.Stat(into + partial); !os.IsNotExist(err) {
		t.Error("left the partial file:", err)
	}
	code, said, wrong = vaulted(t, f, "", private, "backup", "--check",
		into)
	if code != 0 || !strings.Contains(said, "is whole: 1 sessions") ||
		!strings.Contains(said, "the file is encrypted") {
		t.Error(code, said, wrong)
	}
	key := filepath.Join(dir, "key")
	if err := os.WriteFile(key, []byte(private), 0o600); err != nil {
		t.Fatal(err)
	}
	code, said, wrong = vaulted(t, f, config, "", "restore", "--from",
		into, "--identity", key)
	if code != 0 || f.got != 701 || !strings.Contains(said, "restored") {
		t.Error(code, f.got, said, wrong)
	}
	f.got = 0
	code, said, _ = vaulted(t, f, config, private, "restore",
		"--dry-run", "--from", into)
	if code != 0 || f.got != 0 || !strings.Contains(said, "is whole") {
		t.Error("a dry run:", code, f.got, said)
	}
}

// TestABackupThatCannotBeMadeSaysWhy asks for what cannot be done, in each
// way, and checks that nothing is left or lost.
//
//	tests: keeping.backup, keeping.restore, beside, named, secrets
//	behaviour: a refusal says why, and no file is written over or left
//	ft:id=karl.cmd.backup.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	anti-test of: TestBackedUpCheckedAndRestored
//	added: 2026-12-23
func TestABackupThatCannotBeMadeSaysWhy(t *testing.T) {
	t.Parallel()
	public, private := keyFiles(t)
	config := "database made\nbackup-key " + public + "\n"
	dir := t.TempDir()
	there := filepath.Join(dir, "there")
	stale := filepath.Join(dir, "stale")
	// One that begins as an encrypted file does, and is no more of one.
	shut := filepath.Join(dir, "shut")
	err := errors.Join(os.WriteFile(there, []byte("mine"), 0o600),
		os.WriteFile(stale+partial, nil, 0o600),
		os.WriteFile(shut, []byte("age-encryption.org/v1\n"), 0o600))
	if err != nil {
		t.Fatal(err)
	}
	into := filepath.Join(dir, "new")
	f := &fake{events: 3}
	for _, c := range []struct {
		config, input, want string
		args                []string
	}{
		{"", "", "set database", []string{"backup", "--into", into}},
		{"database made\nbackup-key age1not\n", "", "age-keygen",
			[]string{"backup", "--into", into}},
		{config, "", "--into FILE", []string{"backup"}},
		{config, "", "--into makes a new file",
			[]string{"backup", "--into", there}},
		{config, "", "exist", []string{"backup", "--into", stale}},
		{config, "", "--check reads one", []string{"backup", "--into",
			into, "--check", there}},
		{"", "no key\n", "no private key", []string{"backup", "--check",
			shut}},
		{"", private, "cut short", []string{"backup", "--check", shut}},
		{"", private, "no such file", []string{"backup", "--check",
			into}},
		{"", "", "is a directory", []string{"backup", "--check", dir}},
		{"", private, "cut short", []string{"backup", "--check", there}},
		{config, private, "--from FILE", []string{"restore"}},
		{"", private, "set database", []string{"restore", "--from", there}},
		{config, private, "cut short", []string{"restore", "--from",
			there}},
		{config, "", "--identity", []string{"restore", "--from", shut,
			"--identity", into}},
	} {
		code, said, wrong := vaulted(t, f, c.config, c.input, c.args...)
		if code != 1 || !strings.Contains(wrong, c.want) {
			t.Errorf("%v: %d %q %q", c.args, code, said, wrong)
		}
	}
	f.fail = errors.New("the database went")
	code, _, wrong := vaulted(t, f, config, "", "backup", "--into", into)
	if code != 1 || !strings.Contains(wrong, "the database went") {
		t.Error(code, wrong)
	}
	f.fail, f.shut = nil, errors.New("no way in")
	for _, args := range [][]string{
		{"backup", "--into", into},
		{"restore", "--from", there},
	} {
		code, _, wrong := vaulted(t, f, config, private, args...)
		if code != 1 || !strings.Contains(wrong, "no way in") {
			t.Error(args, code, wrong)
		}
	}
	if _, _, err := openVault(context.Background(), "no url"); err == nil {
		t.Error("opened what is no database")
	}
	left, err := os.ReadDir(dir)
	mine, bad := os.ReadFile(there)
	if err != nil || bad != nil || len(left) != 3 ||
		string(mine) != "mine" {
		t.Error("left", left, string(mine), err, bad)
	}
}

// backupOf is a backup of so many made events to a key, in a file.
func backupOf(t *testing.T, events int, public string) string {
	t.Helper()
	into := filepath.Join(t.TempDir(), "karl.backup")
	config := "database made\nbackup-key " + public + "\n"
	code, said, wrong := vaulted(t, &fake{events: events}, config, "",
		"backup", "--into", into)
	if code != 0 {
		t.Fatal(code, said, wrong)
	}
	return into
}

// workloads are the CPU checks of the two verbs: a backup that goes
// nowhere, and a restore's dry run of one.
func workloads(
	t *testing.T, events int, public, private string,
) []pzm.CPUWorkload {
	t.Helper()
	from := backupOf(t, events, public)
	return []pzm.CPUWorkload{
		pzm.NewCPUWorkload("backup", "--dry-run").
			WithStreams(nil, io.Discard),
		pzm.NewCPUWorkload("restore", "--dry-run", "--from", from).
			WithStreams(bytes.NewReader([]byte(private)), io.Discard),
	}
}

// TestANameIsGivenWithoutLinks names what cannot be linked, as on a disk
// with no links, over nothing and over a file.
//
//	tests: give
//	behaviour: where no link can be made it renames, and never over a file
//	ft:id=karl.cmd.backup.give
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	anti-test of: TestBackedUpCheckedAndRestored
//	added: 2026-12-23
func TestANameIsGivenWithoutLinks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// A folder cannot be linked to, and can be renamed.
	from, into := filepath.Join(dir, "from"), filepath.Join(dir, "into")
	there := filepath.Join(dir, "there")
	err := errors.Join(os.Mkdir(from, 0o700),
		os.WriteFile(there, []byte("mine"), 0o600))
	if err != nil {
		t.Fatal(err)
	}
	if err := give(from, there); err == nil {
		t.Error("named over a file")
	}
	// A link to a folder cannot be linked to either, and can be renamed
	// over a file, which must not be done.
	pointer := filepath.Join(dir, "pointer")
	if err := os.Symlink(from, pointer); err != nil {
		t.Fatal(err)
	}
	if err := give(pointer, there); err == nil {
		t.Fatal("named over what was there")
	}
	if err := give(from, into); err != nil {
		t.Error(err)
	}
	if info, err := os.Stat(into); err != nil || !info.IsDir() {
		t.Error("not moved:", err)
	}
}

// untouched is an input that must not be read.
type untouched struct{ t *testing.T }

// Read fails the test.
func (u untouched) Read([]byte) (int, error) {
	u.t.Error("the input was read, and no key was needed")
	return 0, io.EOF
}

// TestWithNoKeyNothingIsEncryptedOrAsked backs up with no backup-key, and
// checks and restores the file.
//
//	tests: keeping.backup, keeping.check, keeping.restore, unlocked
//	behaviour: the file is not encrypted, each verb says so, and none reads
//		the input
//	ft:id=karl.cmd.backup.plain
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=TestBackedUpCheckedAndRestored
//	added: 2026-12-23
func TestWithNoKeyNothingIsEncryptedOrAsked(t *testing.T) {
	t.Parallel()
	into := filepath.Join(t.TempDir(), "karl.backup")
	const config = "database made\n"
	f := &fake{events: 3}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"backup", "--into", into},
			"not encrypted: no backup-key is set"},
		{[]string{"backup", "--dry-run"},
			"not encrypted: no backup-key is set"},
		{[]string{"backup", "--check", into}, "file is not encrypted"},
		{[]string{"restore", "--from", into}, "file is not encrypted"},
		{[]string{"restore", "--dry-run", "--from", into},
			"file is not encrypted"},
		// A key named for a file that needs none is not opened.
		{[]string{"restore", "--from", into, "--identity", "nowhere"},
			"file is not encrypted"},
	} {
		code, said, wrong := vaultedOn(t, f, config, untouched{t},
			c.args...)
		if code != 0 || !strings.Contains(said, c.want) {
			t.Errorf("%v: %d %q %q", c.args, code, said, wrong)
		}
	}
	if f.got != 8 {
		t.Error("restored", f.got, "rows")
	}
}

// TestABackupSaysWhatItDid backs up some megabytes, for true and dry.
//
//	tests: keeping.backup, counting.Write, named, tell
//	behaviour: says whether it backed up, how many megabytes that is, and
//		nothing of events lost when none were
//	ft:id=karl.cmd.backup.said
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	anti-test of: TestBackedUpCheckedAndRestored
//	added: 2026-12-23
func TestABackupSaysWhatItDid(t *testing.T) {
	t.Parallel()
	into := filepath.Join(t.TempDir(), "karl.backup")
	megabytes := regexp.MustCompile(` ([0-9.-]+) MB\n`)
	f := &fake{events: 1, bulk: 2_000_000}
	for opens, args := range map[string][]string{
		"backed up into ": {"backup", "--into", into},
		"would back up: ": {"backup", "--dry-run"},
	} {
		code, said, wrong := vaulted(t, f, "database made\n", "", args...)
		size := 0.0
		if found := megabytes.FindStringSubmatch(said); found != nil {
			size, _ = strconv.ParseFloat(found[1], 64)
		}
		if code != 0 || !strings.HasPrefix(said, opens) ||
			size < 1.8 || size > 3 ||
			strings.Contains(said, "could not be read") {
			t.Error(args, code, said, wrong)
		}
	}
}
