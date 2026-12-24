// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package trial_test

// Made sources of a chosen size, written as files: a Claude transcript and
// a conversation of an archive. Their words are made up, common ones and
// rare as in speech, so that they pack and index as real ones do.

import (
	"bufio"
	"encoding/json/v2"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	// vocabulary is how many words there are.
	vocabulary = 40000
	// big is the size of a large tool result, one in every so many.
	big, seldom = 3 << 20, 300
)

// talk makes made-up words, and tells the time.
type talk struct {
	r     *rand.Rand
	words []string
	pick  *rand.Zipf
	at    time.Time
}

// talking makes words from syllables, the same each time for a seed.
func talking(seed int64) *talk {
	const from, to = "bdfgklmnprstvz", "aeiou"
	r := rand.New(rand.NewSource(seed))
	words := make([]string, vocabulary)
	for i := range words {
		var w []byte
		for range 1 + r.Intn(4) {
			w = append(w, from[r.Intn(len(from))], to[r.Intn(len(to))])
		}
		words[i] = string(w)
	}
	return &talk{r: r, words: words, at: time.Unix(1e9, 0).UTC(),
		pick: rand.NewZipf(r, 1.1, 8, vocabulary-1)}
}

// said is words to about a length in bytes, in lines.
func (t *talk) said(length int) string {
	var b strings.Builder
	for b.Len() < length {
		b.WriteString(t.words[t.pick.Uint64()])
		if t.r.Intn(12) == 0 {
			b.WriteByte('\n')
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// now is the next moment, as a transcript writes it.
func (t *talk) now() string {
	t.at = t.at.Add(time.Second)
	return t.at.Format(time.RFC3339Nano)
}

// sink counts what is written to a file.
type sink struct {
	file *bufio.Writer
	n    int
}

// Write counts and writes.
func (s *sink) Write(p []byte) (int, error) {
	s.n += len(p)
	return s.file.Write(p)
}

// appended writes to the end of a file, and says how much.
func appended(t testing.TB, path string, write func(*sink)) int {
	t.Helper()
	err := os.MkdirAll(filepath.Dir(path), 0o700)
	if err != nil {
		t.Fatal(err)
	}
	const flags = os.O_WRONLY | os.O_CREATE | os.O_APPEND
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	s := &sink{file: bufio.NewWriter(f)}
	write(s)
	if err := s.file.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return s.n
}

// transcript is a made Claude Code session being written.
type transcript struct {
	*talk
	out  *sink
	last string
	n    int
}

// record writes one line of the transcript.
func (s *transcript) record(kind string, message map[string]any) {
	s.n++
	id := fmt.Sprintf("00000000-0000-4000-8000-%012d", s.n)
	line := map[string]any{"type": kind, "uuid": id, "sessionId": "made",
		"timestamp": s.now(), "cwd": "/made", "version": "1.0.0",
		"gitBranch": "main", "parentUuid": s.last, "message": message}
	s.last = id
	text, err := json.Marshal(line, json.Deterministic(true))
	if err == nil {
		_, err = s.out.Write(append(text, '\n'))
	}
	if err != nil {
		panic(err)
	}
}

// exchange is a question, a call, its result and an answer.
func (s *transcript) exchange(result int) {
	call := fmt.Sprintf("toolu_%d", s.n)
	s.record("user", map[string]any{"role": "user",
		"content": s.said(200)})
	s.record("assistant", map[string]any{"role": "assistant",
		"model": "made", "content": []any{
			map[string]any{"type": "text", "text": s.said(300)},
			map[string]any{"type": "tool_use", "id": call, "name": "Bash",
				"input": map[string]any{"command": s.said(100)}}}})
	s.record("user", map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": call,
			"content": s.said(result)}}})
	s.record("assistant", map[string]any{"role": "assistant",
		"model": "made", "content": []any{
			map[string]any{"type": "text", "text": s.said(600)}}})
}

// sessionFile writes exchanges to a transcript until it has grown by so
// many bytes, some results large.
func sessionFile(t testing.TB, projects string, bytes int, seed int64) int {
	t.Helper()
	path := filepath.Join(projects, "-made", "made.jsonl")
	return appended(t, path, func(out *sink) {
		s := &transcript{talk: talking(seed), out: out,
			n: int(seed) * 1_000_000}
		for i := 1; out.n < bytes; i++ {
			result := 1000 + s.r.Intn(8000)
			if i%seldom == 0 {
				result = big
			}
			s.exchange(result)
		}
	})
}

// window is how large one file of the made conversation is.
const window = 8 << 20

// archiveFile writes turns to one file of the made conversation.
func archiveFile(t testing.TB, dir string, n int, talk *talk, bytes int) int {
	t.Helper()
	path := filepath.Join(dir, fmt.Sprintf("%02d-window.md", n))
	return appended(t, path, func(out *sink) {
		fmt.Fprintf(out, "<!-- window %d (made): ChatGPT conversation "+
			"made, exported -->\n\n# made\n", n)
		for i := 1; out.n < bytes; i++ {
			size, who := 300, "OPERATOR"
			if i%2 == 0 {
				size, who = 2000+talk.r.Intn(6000), "assistant"
			}
			if i%(2*seldom) == 0 {
				size = big
			}
			stamp := talk.at.Format("2006-01-02T15:04:05")
			talk.at = talk.at.Add(time.Second)
			fmt.Fprintf(out, "\n### %s  %s\n\n%s\n", stamp, who,
				talk.said(size))
		}
	})
}

// archiveFiles writes a conversation of so many bytes in all, and says how
// many files and bytes.
func archiveFiles(
	t testing.TB, dir string, bytes int, seed int64,
) (files, total int) {
	t.Helper()
	talk := talking(seed)
	for total < bytes {
		files++
		size := min(window, bytes-total)
		total += archiveFile(t, dir, files, talk, size)
	}
	return files, total
}
