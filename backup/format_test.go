// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package backup_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/klauspost/compress/zstd"
	"github.com/the-vorrh/karl/backup"
	"github.com/the-vorrh/karl/store"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
	"pgregory.net/rapid"
)

// rows is a source of these rows.
type rows []store.Row

// Dump shows each.
func (r rows) Dump(
	_ context.Context, visit func(store.Row) error,
) error {
	for _, one := range r {
		if err := visit(one); err != nil {
			return err
		}
	}
	return nil
}

// key is a new pair of age's.
func key(t testing.TB) (*age.HybridRecipient, *age.HybridIdentity) {
	t.Helper()
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return id.Recipient(), id
}

// written is the backup of a source to the keys given, if any.
func written(
	t testing.TB, from backup.Source, to ...age.Recipient,
) []byte {
	t.Helper()
	var out bytes.Buffer
	_, err := backup.Write(context.Background(), &out, from, to, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// read gives every row of a backup, and the counts it ends with.
func read(b []byte, with ...age.Identity) (rows, backup.Counts, error) {
	var got rows
	var counts backup.Counts
	for row, err := range backup.Rows(bytes.NewReader(b), with, &counts,
		nil) {
		if err != nil {
			return got, counts, err
		}
		got = append(got, row)
	}
	return got, counts, nil
}

// anyBytes are bytes that are often text and sometimes not.
func anyBytes(t *rapid.T, label string) []byte {
	return []byte(rapid.OneOf(
		rapid.SampledFrom([]string{"", "claude:a", "a\x00b", "\xff\xfe",
			"東京 \"q\" \\ \n", "{\"base64\":1}"}),
		rapid.String()).Draw(t, label))
}

// moment is a time to the microsecond, or none.
func moment(t *rapid.T) *time.Time {
	if rapid.Bool().Draw(t, "untimed") {
		return nil
	}
	// From before year 1 to long past year 9999, as Postgres holds.
	at := time.UnixMicro(rapid.Int64Range(-2e17, 9e18).Draw(t, "at")).UTC()
	return &at
}

// eventOf is the bytes of a turn that says this.
func eventOf(text string) []byte {
	data, _ := proto.Marshal(vulturev1.Event_builder{
		Turn: vulturev1.Turn_builder{
			Texts: []string{strings.ToValidUTF8(text, "?")}}.Build()}.Build())
	return data
}

// drawnRow is a row of any sort.
func drawnRow(t *rapid.T) store.Row {
	n := func(label string) int64 {
		return rapid.Int64Range(0, 1<<50).Draw(t, label)
	}
	switch rapid.IntRange(0, 3).Draw(t, "sort") {
	case 0:
		return &store.SessionRow{ID: n("sid"), Key: anyBytes(t, "key"),
			Platform: anyBytes(t, "platform"), Native: anyBytes(t, "id"),
			Parent: anyBytes(t, "parent"), About: anyBytes(t, "about"),
			AboutTitle: anyBytes(t, "about title"),
			Called:     anyBytes(t, "called"), TitleNow: anyBytes(t, "title"),
			First: moment(t), Last: moment(t)}
	case 1:
		return &store.NameRow{Session: n("sid"), Event: n("event"),
			Position: n("position"), Kind: 3, Text: anyBytes(t, "text")}
	case 2:
		return &store.MarkRow{Source: anyBytes(t, "source"),
			Mark: anyBytes(t, "mark")}
	}
	e := &store.EventRow{ID: n("id"), Ref: anyBytes(t, "ref"),
		At: moment(t), Kind: int32(rapid.IntRange(0, 9).Draw(t, "kind")),
		Medium: anyBytes(t, "medium")}
	if rapid.Bool().Draw(t, "role") {
		role := int32(rapid.IntRange(0, 3).Draw(t, "of"))
		e.Role = &role
	}
	if e.Lost = rapid.Bool().Draw(t, "lost"); !e.Lost {
		e.Data = rapid.OneOf(rapid.SliceOf(rapid.Byte()),
			rapid.Map(rapid.String(), eventOf)).Draw(t, "data")
	}
	for range rapid.IntRange(0, 3).Draw(t, "holders") {
		e.Places = append(e.Places, store.PlaceRow{Session: n("sid"),
			Position: n("position"), Line: n("line")})
	}
	if rapid.Bool().Draw(t, "starts") {
		e.Starts = &store.BlockRow{Session: n("of"),
			Results: rapid.Bool().Draw(t, "results")}
	}
	return e
}

// plain makes empty and missing bytes alike, which a backup need not tell
// apart.
func plain(all rows) rows {
	for _, row := range all {
		v := reflect.ValueOf(row).Elem()
		for i := range v.NumField() {
			f := v.Field(i)
			if f.Kind() == reflect.Slice && f.Len() == 0 {
				f.SetZero()
			}
		}
	}
	return all
}

// TestWhatIsWrittenIsReadBack writes rows of every shape, and reads them.
//
//	tests: Write, Rows, bytesAs.MarshalJSON, bytesAs.UnmarshalJSON
//	behaviour: every row comes back as it went, bytes and times exact
//	anti-test of: TestCutOrAlteredIsRefused
//	ft:id=karl.backup.format.round_trip
//	ft:role=correctness
//	ft:inputs=property
//	ft:constraints=property
//	ft:objective=none
//	added: 2026-12-23
func TestWhatIsWrittenIsReadBack(t *testing.T) {
	t.Parallel()
	to, with := key(t)
	rapid.Check(t, func(t *rapid.T) {
		var from rows
		want := backup.Counts{}
		for range rapid.IntRange(0, 8).Draw(t, "rows") {
			row := drawnRow(t)
			switch r := row.(type) {
			case *store.SessionRow:
				want.Sessions++
			case *store.NameRow:
				want.Names++
			case *store.MarkRow:
				want.Marks++
			case *store.EventRow:
				want.Events++
				want.Places += len(r.Places)
				if r.Lost {
					want.Lost++
				}
			}
			from = append(from, row)
		}
		// To a key or to none, what is read back is the same.
		var keys []age.Recipient
		if rapid.Bool().Draw(t, "encrypted") {
			keys = []age.Recipient{to}
		}
		var out bytes.Buffer
		said, err := backup.Write(context.Background(), &out, from, keys,
			nil)
		if err != nil {
			t.Fatal(err)
		}
		got, counts, err := read(out.Bytes(), with)
		if err != nil || said != want || counts != want {
			t.Fatal(err, said, counts, want)
		}
		if !reflect.DeepEqual(plain(got), plain(from)) {
			t.Fatalf("got %#v\nwant %#v", got, from)
		}
	})
}

// small is a backup of one of each, to a key or to none.
func small(t testing.TB, to age.Recipient) []byte {
	var keys []age.Recipient
	if to != nil {
		keys = []age.Recipient{to}
	}
	return written(t, rows{
		&store.SessionRow{ID: 1, Key: []byte("claude:a")},
		&store.EventRow{ID: 1, Ref: []byte("made"), Data: []byte("event"),
			Places: []store.PlaceRow{{Session: 1, Position: 1}},
			Starts: &store.BlockRow{Session: 1}},
		&store.MarkRow{Source: []byte("made"), Mark: []byte("1")},
	}, keys...)
}

// TestCutOrAlteredIsRefused cuts a backup at every length and changes each
// of its bytes.
//
//	tests: Check, Rows, reading.ended
//	behaviour: a file cut or altered anywhere is refused
//	anti-test of: TestWhatIsWrittenIsReadBack
//	ft:id=karl.backup.format.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestCutOrAlteredIsRefused(t *testing.T) {
	t.Parallel()
	to, with := key(t)
	whole := small(t, to)
	keys := []age.Identity{with}
	if _, err := backup.Check(bytes.NewReader(whole), keys, nil); err != nil {
		t.Fatal(err)
	}
	for n := range whole {
		changed := bytes.Clone(whole)
		changed[n] ^= 1
		for what, b := range [][]byte{whole[:n], changed} {
			if _, err := backup.Check(bytes.NewReader(b), keys,
				nil); err == nil {
				t.Fatalf("%d: taken, %d of %d", what, n, len(whole))
			}
		}
	}
	longer := append(bytes.Clone(whole), 0)
	_, err := backup.Check(bytes.NewReader(longer), keys, nil)
	if !errors.Is(err, backup.ErrNotWhole) {
		t.Error("with a byte more:", err)
	}
}

// TestOnlyItsKeyOpensIt reads with another key, and reads what is not a
// backup at all.
//
//	tests: Check, Rows
//	behaviour: another key is told apart from a file that is no backup
//	ft:id=karl.backup.format.keys
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestWhatIsWrittenIsReadBack
//	added: 2026-12-23
func TestOnlyItsKeyOpensIt(t *testing.T) {
	t.Parallel()
	to, with := key(t)
	_, other := key(t)
	_, _, err := read(small(t, to), other)
	if err == nil || errors.Is(err, backup.ErrNotWhole) ||
		!strings.Contains(err.Error(), "another") {
		t.Error("another key:", err)
	}
	_, _, err = read([]byte("not a backup at all"), with)
	if !errors.Is(err, backup.ErrNotWhole) {
		t.Error("no backup:", err)
	}
}

// TestKeysSayWhatIsWrong asks with no key, with ones that will not do, and
// with a private key that is none.
//
//	tests: Recipients, Identities
//	behaviour: a key that will not do says how one is made, and no secret;
//		no key is none
//	ft:id=karl.backup.keys.wrong
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestKeysSayWhatIsWrong(t *testing.T) {
	t.Parallel()
	to, with := key(t)
	if got, err := backup.Recipients([]string{to.String()}); err != nil ||
		len(got) != 1 {
		t.Error(got, err)
	}
	// A key of the sort that is not post-quantum.
	const classic = "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2" +
		"kg5sfn9aqmcac8p"
	if got, err := backup.Recipients(nil); err != nil || len(got) != 0 {
		t.Error("no keys:", got, err)
	}
	for _, keys := range [][]string{{"age1not"}, {classic}} {
		_, err := backup.Recipients(keys)
		if err == nil || !strings.Contains(err.Error(), "age-keygen") {
			t.Error(keys, err)
		}
	}
	got, err := backup.Identities(strings.NewReader("# made\n" +
		with.String() + "\n"))
	if err != nil || len(got) != 1 {
		t.Error(got, err)
	}
	secret := with.String()[:40]
	_, err = backup.Identities(strings.NewReader(secret + "\n"))
	if err == nil || strings.Contains(err.Error(), secret[24:]) {
		t.Error("a bad key:", err)
	}
	if _, err := backup.Identities(iotestEOF{}); err == nil {
		t.Error("read a key from nothing")
	}
}

// iotestEOF gives nothing.
type iotestEOF struct{}

// Read is at its end.
func (iotestEOF) Read([]byte) (int, error) { return 0, io.EOF }

// sealed is text compressed and encrypted as a backup is, whatever it says.
func sealed(t testing.TB, to age.Recipient, text string) []byte {
	t.Helper()
	var out bytes.Buffer
	in, err := age.Encrypt(&out, to)
	if err != nil {
		t.Fatal(err)
	}
	packed, err := zstd.NewWriter(in)
	if err != nil {
		t.Fatal(err)
	}
	_, err = packed.Write([]byte(text))
	if err := errors.Join(err, packed.Close(), in.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// ending is a last line for the lines before it, with these counts.
func ending(before, counts string) string {
	sum := sha256.Sum256([]byte(before))
	return before + `{"end":{` + counts + `"sha256":"` +
		hex.EncodeToString(sum[:]) + "\"}}\n"
}

// TestAFileThatOnlyLooksLikeOneIsRefused reads files sealed as backups are,
// whose lines are wrong.
//
//	tests: Rows, reading.begin, reading.next, reading.ended, reading.event
//	behaviour: each wrong line is refused, and a later version said to be
//	ft:id=karl.backup.format.wrong_lines
//	ft:role=correctness
//	ft:inputs=table
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestWhatIsWrittenIsReadBack
//	added: 2026-12-23
func TestAFileThatOnlyLooksLikeOneIsRefused(t *testing.T) {
	t.Parallel()
	to, with := key(t)
	first := "{\"karl backup\":1}\n"
	mark := first + "{\"mark\":{\"source\":\"a\",\"mark\":\"b\"}}\n"
	none := `"sessions":0,"events":0,"places":0,"names":0,"marks":0,`
	one := `"sessions":0,"events":0,"places":0,"names":0,"marks":1,`
	if _, _, err := read(sealed(t, to, ending(mark, one)), with); err != nil {
		t.Fatal("the file the others are made from:", err)
	}
	for text, want := range map[string]string{
		"":                                       "cut short",
		"nothing\n":                              "not one of a backup",
		ending("{\"karl backup\":2}\n", none):    "version 2",
		first:                                    "cut short",
		first + "{}\n":                           "says nothing",
		first + "{\"later\":{}}\n":               "not one of a backup",
		first + "{\"event\":{\"ref\":\"xx\"}}\n": "invalid byte",
		first + `{"event":{"body":{"later":1}}}` + "\n": "cannot read",
		ending(mark, none): "it says",
		mark + "{\"end\":{" + one + "\"sha256\":\"0\"}}\n": "hash",
		ending(mark, one) + "{}\n":                         "follows the last",
		first + `{"mark":{"source":{"base64":1}}}` + "\n":  "not one of",
	} {
		_, _, err := read(sealed(t, to, text), with)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
}

// full takes so many writes and fails the next.
type full struct{ left int }

// errFull is its failure.
var errFull = errors.New("made full")

// Write takes p, or fails.
func (f *full) Write(p []byte) (int, error) {
	if f.left--; f.left < 0 {
		return 0, errFull
	}
	return len(p), nil
}

// failing is a source that fails, or gives what is no row.
type failing struct{ err error }

// Dump gives nothing that can be written.
func (f failing) Dump(
	_ context.Context, visit func(store.Row) error,
) error {
	if f.err != nil {
		return f.err
	}
	return visit(nil)
}

// TestAWriteThatFailsSaysSo writes where writing fails, at each write, and
// from sources that fail.
//
//	tests: Write, writing.row
//	behaviour: a failure to write or to read is returned, with no counts
//	ft:id=karl.backup.format.write_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestWhatIsWrittenIsReadBack
//	added: 2026-12-23
func TestAWriteThatFailsSaysSo(t *testing.T) {
	t.Parallel()
	to, _ := key(t)
	keys := []age.Recipient{to}
	ctx := context.Background()
	// Enough that compressed bytes leave while lines still come, and that
	// pacing is called, with one line longer than the room kept.
	noise := make([]byte, 900<<10)
	// One longer than is written as JSON, which goes out in pieces.
	longer := make([]byte, 1100<<10)
	random := rand.NewChaCha8([32]byte{})
	_, _ = random.Read(noise)
	_, _ = random.Read(longer)
	from := rows{&store.EventRow{ID: 1, Data: noise},
		&store.EventRow{ID: 2, Data: longer}}
	for range 600 {
		from = append(from, &store.MarkRow{})
	}
	paced := 0
	for writes := 0; ; writes++ {
		_, err := backup.Write(ctx, &full{writes}, from, keys,
			func() { paced++ })
		if err == nil {
			if writes < 2 || paced == 0 {
				t.Error("written in", writes, "and paced", paced)
			}
			break
		}
		if !errors.Is(err, errFull) {
			t.Fatal(writes, err)
		}
	}
	gone := errors.New("made gone")
	for _, src := range []backup.Source{failing{gone}, failing{}} {
		counts, err := backup.Write(ctx, io.Discard, src, keys, nil)
		if err == nil || counts != (backup.Counts{}) {
			t.Error(counts, err)
		}
	}
	to2, with := key(t)
	paced = 0
	_, err := backup.Check(bytes.NewReader(written(t, from, to2)),
		[]age.Identity{with}, func() { paced++ })
	if err != nil || paced == 0 {
		t.Error("read, and paced", paced, err)
	}
	for writes := 0; ; writes++ {
		_, err := backup.Write(ctx, &full{writes}, from, nil, nil)
		if err == nil {
			break
		}
		if !errors.Is(err, errFull) {
			t.Fatal("not encrypted:", writes, err)
		}
	}
}

// TestAnEventIsReadableWhenThatIsExact looks at the lines of three events.
//
//	tests: Write, readable, writing.long, Rows
//	behaviour: an event is JSON when that gives its bytes back, and else them
//	ft:id=karl.backup.format.forms
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAFileThatOnlyLooksLikeOneIsRefused
//	added: 2026-12-23
func TestAnEventIsReadableWhenThatIsExact(t *testing.T) {
	t.Parallel()
	to, with := key(t)
	plain := eventOf("quokka is decided")
	// A field a later vulture might add.
	unknown := append(bytes.Clone(plain), 0xc2, 0xb8, 0x02, 0x02, 'h', 'i')
	long := eventOf(strings.Repeat("quokka ", 200_000))
	from := rows{&store.EventRow{ID: 1, Data: plain},
		&store.EventRow{ID: 2, Data: unknown},
		&store.EventRow{ID: 3, Data: long}}
	whole := written(t, from, to)
	opened, err := age.Decrypt(bytes.NewReader(whole), with)
	if err != nil {
		t.Fatal(err)
	}
	unpacked, err := zstd.NewReader(opened)
	if err != nil {
		t.Fatal(err)
	}
	defer unpacked.Close()
	text, err := io.ReadAll(unpacked)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(text), "\n")
	for i, want := range []string{
		`"body":{"turn":{"texts":["quokka is decided"]}}`,
		`"data":"`, `"places":[],"data":"`,
	} {
		if !strings.Contains(lines[i+1], want) {
			t.Errorf("line %d lacks %s: %.200s", i+1, want, lines[i+1])
		}
	}
	got, _, err := read(whole, with)
	if err != nil || len(got) != 3 {
		t.Fatal(len(got), err)
	}
	for i, r := range got {
		was := from[i].(*store.EventRow).Data
		if !bytes.Equal(r.(*store.EventRow).Data, was) {
			t.Error("event", i+1, "differs")
		}
	}
}

// TestWithNoKeyItIsPlain writes a backup to no key, and cuts it at every
// length and changes each of its bytes.
//
//	tests: Write, Sealed, Rows, reading.ended
//	behaviour: with no key it is zstd alone, and a cut or altered one is
//		refused unless it says just what was written
//	ft:id=karl.backup.format.plain
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestCutOrAlteredIsRefused
//	added: 2026-12-23
func TestWithNoKeyItIsPlain(t *testing.T) {
	t.Parallel()
	from := rows{
		&store.SessionRow{ID: 1, Key: []byte("claude:a")},
		&store.EventRow{ID: 1, Ref: []byte("made"),
			Data:   eventOf("quokka is decided"),
			Places: []store.PlaceRow{{Session: 1, Position: 1}}},
		&store.MarkRow{Source: []byte("made"), Mark: []byte("1")},
	}
	whole := written(t, from)
	if !bytes.HasPrefix(whole, []byte{0x28, 0xb5, 0x2f, 0xfd}) {
		t.Fatalf("not zstd: %x", whole[:8])
	}
	sealed, err := backup.Sealed(bytes.NewReader(whole))
	if err != nil || sealed {
		t.Fatal(sealed, err)
	}
	want, counts, err := read(whole)
	if err != nil || counts.Events != 1 || len(want) != 3 {
		t.Fatal(counts, err)
	}
	for n := range whole {
		if _, _, err := read(whole[:n]); !errors.Is(err,
			backup.ErrNotWhole) {
			t.Fatalf("cut at %d of %d: %v", n, len(whole), err)
		}
		// zstd passes over a few bits that say nothing.
		changed := bytes.Clone(whole)
		changed[n] ^= 1
		got, _, err := read(changed)
		if err == nil && !reflect.DeepEqual(got, want) {
			t.Fatalf("byte %d changed what was read", n)
		}
	}
	if _, _, err := read(append(bytes.Clone(whole), 0)); !errors.Is(err,
		backup.ErrNotWhole) {
		t.Error("with a byte more:", err)
	}
}

// TestSealedIsToldByItsBeginning looks at files of each sort, one too
// short to say and one that cannot be read.
//
//	tests: Sealed, unlock
//	behaviour: only a file that begins as age does is taken as encrypted
//	ft:id=karl.backup.format.sealed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestSealedIsToldByItsBeginning(t *testing.T) {
	t.Parallel()
	to, _ := key(t)
	for text, want := range map[string]bool{
		string(small(t, to)): true, string(small(t, nil)): false,
		"age-encry": false, "": false, "nothing of the sort": false,
	} {
		got, err := backup.Sealed(strings.NewReader(text))
		if err != nil || got != want {
			t.Errorf("%.20q: %v %v", text, got, err)
		}
	}
	if _, err := backup.Sealed(unreadable{}); err == nil {
		t.Error("told of what cannot be read")
	}
	_, _, err := read(small(t, to))
	if err == nil || !strings.Contains(err.Error(), "encrypted") {
		t.Error("read with no key:", err)
	}
}

// unreadable cannot be read at any place.
type unreadable struct{}

// ReadAt fails.
func (unreadable) ReadAt([]byte, int64) (int, error) { return 0, errFull }

// TestPacedOnceForSoManyLines counts the calls to paced, which is what
// --share rests between, over some three units of 500 lines.
//
//	tests: Write, Check
//	behaviour: paced is called once for each 500 lines, written or read
//	ft:id=karl.backup.format.paced
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestWhatIsWrittenIsReadBack
//	added: 2026-12-23
func TestPacedOnceForSoManyLines(t *testing.T) {
	t.Parallel()
	from := make(rows, 1600)
	for i := range from {
		from[i] = &store.MarkRow{}
	}
	var out bytes.Buffer
	var wrote, checked int
	_, err := backup.Write(context.Background(), &out, from, nil,
		func() { wrote++ })
	if err != nil {
		t.Fatal(err)
	}
	_, err = backup.Check(&out, nil, func() { checked++ })
	if err != nil || wrote != 3 || checked != 3 {
		t.Error("paced writing", wrote, "and reading", checked, err)
	}
}
