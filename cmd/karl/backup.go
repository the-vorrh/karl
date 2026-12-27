package main

// karl backup writes all karl holds to one encrypted file, and karl restore
// puts it into an empty database. Both read and write the database
// themselves, so neither needs karl running, and a backup may be made while
// it is.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"os"

	"filippo.io/age"
	"github.com/the-vorrh/karl/backup"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/puzzlemouth/pzm"
	"github.com/the-vorrh/puzzlemouth/verb"
)

// vault is what a backup is made of and restored into, as *store.Store is.
type vault interface {
	backup.Source
	Load(ctx context.Context, rows iter.Seq2[store.Row, error]) (
		store.Loaded, error)
}

// vaults opens the store at a url, and returns what closes it.
type vaults func(context.Context, string) (vault, func(), error)

// openVault opens karl's database.
func openVault(ctx context.Context, url string) (vault, func(), error) {
	s, err := store.Open(ctx, url)
	if err != nil {
		return nil, nil, err
	}
	return s, s.Close, nil
}

// keeping are the means of the verbs that back up and restore.
type keeping struct {
	get  func(pzm.Call) settings
	open vaults
}

// The two pages.
const (
	backupPage verb.Page = `# backup

All karl holds, in one file. --into makes it, never over one, while karl
goes on working. With backup-key in the config it is encrypted to those
public keys; with none it is not encrypted, and says so.

--check reads one whole and says what is in it. An encrypted one needs the
private key, from --identity, a file, or else from the input.`

	restorePage verb.Page = `# restore

Puts a backup into the database the config names, which must be empty. A
file that is cut or altered leaves it empty. For an encrypted one the
private key is read from --identity, a file, or else from the input; one
that is not encrypted needs neither. karl builds its index again when it
next runs.`
)

// identityFlag names where the private key is.
var identityFlag = pzm.Value("identity", verb.NoShort,
	"the file of the private key; the input when not given")

// declare adds backup and restore.
func (k keeping) declare(t *pzm.Tool) {
	writes := verb.NewFacts(verb.WritesTo("the file --into names, made "+
		"new"), verb.LeavesAlone, verb.ThisMachine, verb.NoOne,
		verb.FullCPU)
	t.Declare(pzm.NewCommand("backup", "writes all of karl to one file",
		backupPage, "Example_backup", writes, k.backup).
		WithArguments().WithFlags(identityFlag,
		pzm.Value("into", verb.NoShort, "a file to make and write"),
		pzm.Value("check", verb.NoShort, "a backup to read and check")))
	fills := verb.NewFacts(verb.WritesTo("karl's database, when empty"),
		verb.LeavesAlone, verb.ThisMachine, verb.NoOne, verb.FullCPU)
	t.Declare(pzm.NewCommand("restore", "fills an empty karl from a backup",
		restorePage, "Example_restore", fills, k.restore).
		WithArguments().WithFlags(identityFlag,
		pzm.Value("from", verb.NoShort, "the backup to restore")))
}

// database is the url the config gives.
func (k keeping) database(call pzm.Call) (string, error) {
	url := k.get(call).Database
	if url == "" {
		return "", errors.New("set database in " + file)
	}
	return url, nil
}

// secrets reads the private keys a call names.
func secrets(call pzm.Call) ([]age.Identity, error) {
	path := call.Value("identity")
	if path == "" {
		path = "-"
	}
	from, err := call.Open(path)
	if err != nil {
		return nil, fmt.Errorf("--identity: %w", err)
	}
	defer func() { _ = from.Close() }()
	return backup.Identities(from)
}

// backup is karl backup.
func (k keeping) backup(call pzm.Call) error {
	into, check := call.Value("into"), call.Value("check")
	switch {
	case check != "" && into != "":
		return errors.New("--into makes a backup and --check reads one")
	case check != "":
		return k.check(call, check)
	}
	url, err := k.database(call)
	if err != nil {
		return err
	}
	keys, err := backup.Recipients(k.get(call).BackupKeys)
	if err != nil {
		return err
	}
	if into == "" && !call.DryRun() {
		return errors.New("say where with --into FILE")
	}
	return k.write(call, url, into, keys)
}

// write makes the backup, beside its name until it is whole.
func (k keeping) write(
	call pzm.Call, url, into string, keys []age.Recipient,
) error {
	ctx := context.Background()
	held, done, err := k.open(ctx, url)
	if err != nil {
		return err
	}
	defer done()
	out, finish, err := beside(into, call.DryRun())
	if err != nil {
		return err
	}
	defer seldom()()
	paced, refused := pace(call.Share())
	counts, err := backup.Write(ctx, out, held, keys, paced)
	size, err := finish(errors.Join(err, *refused))
	if err != nil {
		return err
	}
	said := "backed up into " + into
	if call.DryRun() {
		said = "would back up"
	}
	how := notEncrypted
	if len(keys) > 0 {
		how = fmt.Sprintf("encrypted to the %d backup-key the config "+
			"sets", len(keys))
	}
	return tell(call, said, size, counts, how)
}

// counting counts what is written to it, to say how much would be.
type counting struct{ n int64 }

// Write takes all of p.
func (c *counting) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return len(p), nil
}

// partial is what a backup is called until it is whole.
const partial = ".partial"

// beside opens a file to write a backup into, which finish names once it is
// whole, or removes. A dry run writes nowhere.
func beside(
	into string, dry bool,
) (io.Writer, func(error) (int64, error), error) {
	if dry {
		none := &counting{}
		return none, func(err error) (int64, error) {
			return none.n, err
		}, nil
	}
	if _, err := os.Lstat(into); !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("--into makes a new file, "+
			"and %s: %w", into, errors.Join(fs.ErrExist, err))
	}
	// #nosec G304 -- the person names the file, which must be new
	f, err := os.OpenFile(into+partial,
		os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("--into: %w", err)
	}
	return f, func(err error) (int64, error) { return named(f, into, err) },
		nil
}

// named gives a finished backup its name, which is never taken from another
// file, or removes one that did not finish.
func named(f *os.File, into string, err error) (int64, error) {
	var size int64
	if err == nil {
		err = f.Sync()
	}
	if info, failed := f.Stat(); failed == nil {
		size = info.Size()
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		err = give(f.Name(), into)
	}
	if err != nil {
		err = errors.Join(err, os.Remove(f.Name()))
	}
	return size, err
}

// give moves a file to the name into, unless a file has it.
func give(from, into string) error {
	// A link fails where a file is, which a rename would not.
	linked := os.Link(from, into)
	if linked == nil {
		return os.Remove(from)
	}
	// Some file systems have no links, as on many removable and network
	// disks. There, look and then rename.
	if _, err := os.Lstat(into); !errors.Is(err, fs.ErrNotExist) {
		return linked
	}
	return os.Rename(from, into)
}

// What is said of a backup's encryption.
const (
	notEncrypted = "not encrypted: no backup-key is set"
	wasPlain     = "the file is not encrypted"
	wasSealed    = "the file is encrypted"
)

// tell says what a backup holds, and how it is kept.
func tell(
	call pzm.Call, what string, size int64, c backup.Counts, how string,
) error {
	_, err := fmt.Fprintf(call.Out(), "%s: %d sessions, %d events, %d "+
		"places, %d names, %d marks, %.1f MB\n%s\n", what, c.Sessions,
		c.Events, c.Places, c.Names, c.Marks, float64(size)/1e6, how)
	if c.Lost > 0 && err == nil {
		_, err = fmt.Fprintf(call.Out(), "%d events could not be read "+
			"from the database, and are kept as lost\n", c.Lost)
	}
	return err
}

// opened is a backup to read, with what is needed to read it.
type opened struct {
	in   io.Reader
	keys []age.Identity
	size int64
	how  string
}

// unlocked opens a backup, asks for the private keys if it is encrypted,
// and calls do. One that is not is never waited on for a key.
func unlocked(call pzm.Call, path string, do func(opened) error) error {
	// #nosec G304 -- the person names the backup to read
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	sealed, err := backup.Sealed(f)
	if err != nil {
		return err
	}
	file := opened{in: f, size: info.Size(), how: wasPlain}
	if sealed {
		file.how = wasSealed
		if file.keys, err = secrets(call); err != nil {
			return err
		}
	}
	return do(file)
}

// check is karl backup --check.
func (k keeping) check(call pzm.Call, path string) error {
	return unlocked(call, path, func(file opened) error {
		defer seldom()()
		paced, refused := pace(call.Share())
		counts, err := backup.Check(file.in, file.keys, paced)
		if err := errors.Join(err, *refused); err != nil {
			return err
		}
		return tell(call, path+" is whole", file.size, counts, file.how)
	})
}

// restore is karl restore.
func (k keeping) restore(call pzm.Call) error {
	from := call.Value("from")
	url, err := k.database(call)
	if err != nil {
		return err
	}
	if from == "" {
		return errors.New("say which backup with --from FILE")
	}
	// A dry run reads the backup through and puts nothing anywhere.
	if call.DryRun() {
		return k.check(call, from)
	}
	return unlocked(call, from, func(file opened) error {
		return k.fill(call, url, file)
	})
}

// fill puts a backup into the database.
func (k keeping) fill(call pzm.Call, url string, file opened) error {
	ctx := context.Background()
	into, done, err := k.open(ctx, url)
	if err != nil {
		return err
	}
	defer done()
	var counts backup.Counts
	defer seldom()()
	paced, refused := pace(call.Share())
	_, err = into.Load(ctx,
		backup.Rows(file.in, file.keys, &counts, paced))
	if err := errors.Join(err, *refused); err != nil {
		return err
	}
	return tell(call, "restored", file.size, counts, file.how)
}
