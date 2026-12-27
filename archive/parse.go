package archive

// Reading one file, a line at a time. What is kept of a turn is where its
// words are and a hash of them, so that reading a file holds no more than
// one turn of it.

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// stampLayout is how headers write time. They carry no zone and are UTC.
const stampLayout = "2006-01-02T15:04:05"

// The opening comment of a file says which of two kinds it is, and the
// header pattern is strict so that markdown in a message stays text.
var (
	liveComment = regexp.MustCompile(
		`^<!-- window \d+: everything said between compaction `)
	importedComment = regexp.MustCompile(
		`^<!-- window \d+ \([^)]*\): ChatGPT conversation\b`)
	conversationID = regexp.MustCompile(`^ ([^\s,]+),`)
	header         = regexp.MustCompile(
		`^### (\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)  (OPERATOR|assistant)$`)
)

// errLive ends the reading of a live session's file, which is not ours.
var errLive = errors.New("a live file")

// file is what one imported file holds. Its turns are kept only when they
// are asked for.
type file struct {
	id, title string
	turns     []turn
	// headers counts the messages the file opens, apart from the turns.
	headers int64
	// path and sum are where the file is and the hash of its bytes.
	path string
	sum  [sha256.Size]byte
}

// turn is one message: the line of its header, counted from one, and where
// its words are in its file.
type turn struct {
	line int64
	time time.Time
	role vulturev1.Role
	path string
	// from and size are the bytes under the header.
	from, size int64
	// sum is the hash of the words.
	sum [sha256.Size]byte
}

// reading is one file part way through.
type reading struct {
	file
	// keep says the turns are wanted.
	keep bool
	// lines counts those read, and at is where the next begins.
	lines, at int64
	// closed says the opening comment has, and titled that a title came.
	closed, titled bool
	// open is the turn under way, or nil, body its words and bodied how
	// many lines they are.
	open   *turn
	body   strings.Builder
	bodied int
}

// load reads one file, keeping its turns if asked. On error the file still
// carries the conversation id, if that could be read.
func load(path string, keep bool) (file, error) {
	// #nosec G304 -- a file listed in a folder the config names
	from, err := os.Open(path)
	if err != nil {
		return file{}, fmt.Errorf("archive: %w", err)
	}
	defer from.Close()
	r := &reading{file: file{path: path}, keep: keep}
	sum := sha256.New()
	err = r.all(bufio.NewReader(io.TeeReader(from, sum)), sum)
	if errors.Is(err, errLive) {
		return file{}, nil
	}
	return r.file, err
}

// all reads every line, and finishes what they left open.
func (r *reading) all(in *bufio.Reader, sum hash.Hash) error {
	for {
		line, err := in.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("archive: %w", err)
		}
		if line != "" || r.lines == 0 {
			size := int64(len(line))
			if header.MatchString(strings.TrimSuffix(line, "\n")) {
				r.headers++
			}
			bad := r.take(strings.TrimSuffix(line, "\n"))
			if bad != nil {
				return bad
			}
			r.at += size
		}
		if err != nil {
			break
		}
	}
	sum.Sum(r.sum[:0])
	return r.end()
}

// take deals with one line, its newline taken off.
func (r *reading) take(line string) error {
	r.lines++
	switch {
	case r.lines == 1 && liveComment.MatchString(line):
		return errLive
	case !r.closed:
		return r.comment(line)
	case header.MatchString(line):
		return r.header(line)
	case r.open == nil:
		return r.preamble(line)
	}
	if r.bodied > 0 {
		r.body.WriteByte('\n')
	}
	r.body.WriteString(line)
	r.bodied++
	return nil
}

// comment reads the opening comment, which names the conversation. It has to
// close before the first turn, or a message could seem to close it.
func (r *reading) comment(line string) error {
	if r.lines == 1 {
		kind := importedComment.FindString(line)
		if kind == "" {
			return fail(r.path, 1, "unknown opening comment")
		}
		id := conversationID.FindStringSubmatch(line[len(kind):])
		if id == nil || !utf8.ValidString(id[1]) {
			return fail(r.path, 1, "no conversation id")
		}
		r.id = id[1]
	}
	if header.MatchString(line) {
		return fail(r.path, 1, "opening comment is not closed")
	}
	r.closed = strings.HasSuffix(line, "-->")
	return nil
}

// preamble reads what lies between the comment and the first turn, which
// may only be the title and blank lines.
func (r *reading) preamble(line string) error {
	if strings.TrimSpace(line) == "" {
		return nil
	}
	rest, ok := strings.CutPrefix(line, "# ")
	if !ok || r.titled {
		return fail(r.path, int(r.lines), "words before first turn")
	}
	if !utf8.ValidString(rest) {
		return fail(r.path, int(r.lines), "title is not utf-8")
	}
	r.title, r.titled = rest, true
	return nil
}

// header ends the turn under way and begins one.
func (r *reading) header(line string) error {
	if err := r.finish(); err != nil {
		return err
	}
	m := header.FindStringSubmatch(line)
	role := vulturev1.Role_ROLE_USER
	if m[2] == "assistant" {
		role = vulturev1.Role_ROLE_ASSISTANT
	}
	at, err := time.Parse(stampLayout, m[1])
	if err != nil {
		why := fmt.Errorf("bad stamp: %w", err).Error()
		return fail(r.path, int(r.lines), why)
	}
	r.open = &turn{line: r.lines, time: at, role: role, path: r.path,
		from: r.at + int64(len(line)) + 1}
	return nil
}

// finish checks the words of the turn under way, and keeps it if wanted.
// Words that are not utf-8 are refused, since an event cannot hold them.
func (r *reading) finish() error {
	t := r.open
	if t == nil {
		return nil
	}
	words := text(r.body.String())
	r.body.Reset()
	r.bodied = 0
	if !utf8.ValidString(words) {
		return fail(r.path, int(t.line), "words are not utf-8")
	}
	t.size, t.sum = max(r.at-t.from, 0), hashed(words)
	if r.keep {
		r.turns = append(r.turns, *t)
	}
	r.open = nil
	return nil
}

// end finishes the last turn, and refuses a file whose comment never closed.
func (r *reading) end() error {
	if !r.closed {
		return fail(r.path, 1, "opening comment is not closed")
	}
	return r.finish()
}

// text is a message's words, given the lines under its header. It drops the
// one blank line the format puts on each side of a message; any further
// blank lines were the message's own.
func text(under string) string {
	return strings.TrimSuffix(strings.TrimPrefix(under, "\n"), "\n")
}

// words reads a turn's words again from its file, which must hold what it
// held.
func (t turn) words(from io.ReaderAt) (string, error) {
	// A builder gives its bytes as a string without copying them again.
	var under strings.Builder
	under.Grow(int(t.size))
	_, err := io.Copy(&under, io.NewSectionReader(from, t.from, t.size))
	if err != nil {
		return "", fmt.Errorf("archive: %w", err)
	}
	words := text(strings.TrimSuffix(under.String(), "\n"))
	if hashed(words) != t.sum {
		return "", changed(t.path)
	}
	return words, nil
}

// hashed is the hash of words, a piece at a time, so that hashing them
// does not copy them whole.
func hashed(words string) (sum [sha256.Size]byte) {
	h := sha256.New()
	var piece [8 << 10]byte
	for len(words) > 0 {
		n := copy(piece[:], words)
		_, _ = h.Write(piece[:n])
		words = words[n:]
	}
	h.Sum(sum[:0])
	return sum
}

// changed says a file is not as it was when it was listed.
func changed(path string) error {
	return fmt.Errorf("archive: %s: changed while it was read", path)
}

// fail names the file and line, and never quotes the words there.
func fail(path string, line int, why string) error {
	return fmt.Errorf("archive: %s:%d: %s", path, line, why)
}
