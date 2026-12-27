package archive

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"unicode/utf8"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// platform is where all imported conversations happened.
const platform = "chatgpt"

// conversation is all that the directories hold of one conversation.
type conversation struct {
	id string
	// copies has one for each directory holding it, in order of path.
	copies []*version
}

// version is what one directory holds of a conversation.
type version struct {
	// from is the directory's place among those given.
	from        int
	name, title string
	// parts are the files read, in order.
	parts []part
	// files lists each file read and the hash of its bytes.
	files []byte
}

// part is one file of a copy, and the hash of its bytes when listed.
type part struct {
	path string
	sum  [sha256.Size]byte
}

// stampForm goes up when the same files would be read differently, so that
// what is already stored is read again.
const stampForm = 3

// shelf collects conversations as their files are read.
type shelf struct {
	order []*conversation
	byID  map[string]*conversation
	// broken holds the ids that must not be yielded.
	broken map[string]bool
	// lost says something could be part of any conversation.
	lost bool
	// several says more than one directory is being read.
	several bool
	errs    []error
}

// gather reads every directory and returns the conversations that are
// whole, along with one error for each thing that could not be read. It
// takes the directories in order of path, so that the order they are given
// in changes nothing but which name holds.
func gather(dirs []Dir) ([]*conversation, []error) {
	s := &shelf{
		byID:   map[string]*conversation{},
		broken: map[string]bool{}, several: len(dirs) > 1,
	}
	order := make([]int, len(dirs))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Compare(dirs[a].Path, dirs[b].Path)
	})
	for _, i := range order {
		s.read(dirs[i], i)
	}
	if s.lost {
		return nil, s.errs
	}
	whole := slices.DeleteFunc(s.order, func(c *conversation) bool {
		return s.broken[c.id]
	})
	return whole, s.errs
}

// read shelves every file of one directory.
func (s *shelf) read(dir Dir, from int) {
	if !utf8.ValidString(dir.Name) {
		s.lose(errors.New("archive: an agent name that is not utf-8"))
		return
	}
	path, err := filepath.Abs(dir.Path)
	var names []string
	if err == nil {
		names, err = list(path)
	}
	if err == nil && len(names) == 0 && s.several {
		err = fmt.Errorf("archive: %s: no window files", path)
	}
	if err != nil {
		s.lose(err)
		return
	}
	for _, name := range names {
		f, err := load(filepath.Join(path, name), false)
		s.add(f, version{from: from, name: dir.Name}, err)
	}
}

// lose records an error after which no conversation can be trusted to be
// whole.
func (s *shelf) lose(err error) {
	s.lost = true
	s.errs = append(s.errs, fmt.Errorf("%w; so nothing is yielded", err))
}

// add puts one file's turns with the rest of its conversation. A live
// file has neither an id nor an error, and is passed over.
func (s *shelf) add(f file, of version, err error) {
	switch {
	case err != nil && f.id == "":
		s.lose(err)
	case err != nil:
		s.broken[f.id] = true
		s.errs = append(s.errs, err)
	case f.id != "":
		s.join(f, of)
	}
}

// join appends a file to its directory's copy of its conversation. A later
// title replaces an earlier one, as a later name does.
func (s *shelf) join(f file, of version) {
	c := s.byID[f.id]
	if c == nil {
		c = &conversation{id: f.id}
		s.byID[f.id] = c
		s.order = append(s.order, c)
	}
	n := len(c.copies)
	if n == 0 || c.copies[n-1].from != of.from {
		c.copies = append(c.copies, &of)
		n++
	}
	v := c.copies[n-1]
	v.title = cmp.Or(f.title, v.title)
	v.parts = append(v.parts, part{f.path, f.sum})
	v.files = fmt.Appendf(v.files, "%q %x\n", f.path, f.sum)
}

// given is the copies in the order their directories were given.
func (c *conversation) given() []*version {
	return slices.SortedStableFunc(slices.Values(c.copies),
		func(a, b *version) int { return a.from - b.from })
}

// source shapes a conversation: the agent's names, then its turns.
func (c *conversation) source() stream.Source {
	var title string
	var names []string
	for _, v := range c.given() {
		title, names = cmp.Or(v.title, title), append(names, v.name)
	}
	about := &vulturev1.Session{}
	about.SetId(c.id)
	if title != "" {
		about.SetTitle(title)
	}
	key := platform + ":" + c.id
	account := &stream.Account{}
	return stream.Source{
		Session: stream.Session{Key: key, Platform: platform,
			About: about},
		Stamp: c.stamp(), Whole: true, Items: c.items(names, account),
		Account: func() stream.Account { return *account },
	}
}

// stamp changes with any file of the conversation and with the names given
// to the agent. It comes from the very bytes the turns were read from.
func (c *conversation) stamp() string {
	all := fmt.Appendf(nil, "%d\n", stampForm)
	for _, v := range c.given() {
		all = fmt.Appendf(all, "%q\n%s", v.name, v.files)
	}
	return fmt.Sprintf("%x", sha256.Sum256(all))
}

// named makes the events that say who the agent was, leaving out the empty.
// Each name is given once, where it was last, so that the last holds.
func (c *conversation) named(names []string) (items []stream.Item) {
	for i, name := range names {
		if name == "" || slices.Contains(names[i+1:], name) {
			continue
		}
		kind := vulturev1.NameKind_NAME_KIND_AGENT
		made := vulturev1.Name_builder{
			Cite: c.cite(0), Kind: &kind, Text: &name,
		}.Build()
		items = append(items, stream.Item{
			Key: fmt.Sprintf("%s:%s:name:%x", platform, c.id,
				sha256.Sum256([]byte(name))),
			Position: int64(len(items) + 1),
			Event:    vulturev1.Event_builder{Name: made}.Build(),
		})
	}
	return items
}

// cite points at a line of the file read, or at the conversation alone when
// the line is zero.
func (c *conversation) cite(line int64) *vulturev1.Cite {
	cite := &vulturev1.Cite{}
	cite.SetSession(c.id)
	if line > 0 {
		cite.SetLine(line)
	}
	return cite
}

// items gives the agent's names and then the turns, reading the files again
// each time it is ranged over. It fails if one of them is not as it was.
func (c *conversation) items(names []string,
	account *stream.Account) iter.Seq2[stream.Item, error] {
	return func(yield func(stream.Item, error) bool) {
		named := c.named(names)
		for _, item := range named {
			if !yield(item, nil) {
				return
			}
		}
		turns, err := c.merged(account)
		if err == nil {
			err = c.give(turns, int64(len(named)), yield)
		}
		if err != nil {
			yield(stream.Item{}, err)
		}
	}
}

// merged is the turns of every copy as one run, without their words.
func (c *conversation) merged(account *stream.Account) ([]keyed, error) {
	chains := make([][]keyed, len(c.copies))
	var headers, loaded int64
	for i, v := range c.copies {
		var turns []turn
		for _, p := range v.parts {
			f, err := load(p.path, true)
			if err != nil {
				return nil, err
			}
			if f.sum != p.sum {
				return nil, changed(p.path)
			}
			turns = append(turns, f.turns...)
			headers += f.headers
		}
		chains[i] = c.keys(turns)
		loaded += int64(len(turns))
	}
	// A message two copies share is given once.
	all := merge(chains)
	kept := int64(len(all))
	*account = stream.Account{Units: headers, Of: map[string]int64{
		stream.UnitKept: kept, stream.UnitLeft: loaded - kept}}
	if loaded > kept {
		account.Loss = map[string]int64{leftCopy: loaded - kept}
	}
	return all, nil
}

// leftCopy is what an account calls a message left for being in two
// copies.
const leftCopy = stream.UnitLeft + " copy"

// give reads each turn's words and yields its item, after so many others.
func (c *conversation) give(
	turns []keyed, after int64, yield func(stream.Item, error) bool,
) error {
	files := opened{}
	defer files.close()
	for i, k := range turns {
		from, err := files.at(k.turn.path)
		if err != nil {
			return err
		}
		words, err := k.turn.words(from)
		if err != nil {
			return err
		}
		item := stream.Item{Key: k.key, Time: k.turn.time,
			Position: after + int64(i) + 1,
			Event:    c.event(k.turn, words)}
		if !yield(item, nil) {
			return nil
		}
	}
	return nil
}

// opened are the files being read from, by path.
type opened map[string]*os.File

// at is the file at a path, opened once.
func (all opened) at(path string) (*os.File, error) {
	if f := all[path]; f != nil {
		return f, nil
	}
	// #nosec G304 -- a file listed in a folder the config names
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("archive: %w", err)
	}
	all[path] = f
	return f, nil
}

// close closes them. Nothing was written, so there is nothing to lose.
func (all opened) close() {
	for _, f := range all {
		_ = f.Close()
	}
}

// event is a turn as vulture gives one.
func (c *conversation) event(t turn, words string) *vulturev1.Event {
	kind := vulturev1.TurnKind_TURN_KIND_PLAIN
	if t.role == vulturev1.Role_ROLE_USER {
		kind = vulturev1.TurnKind_TURN_KIND_TYPED
	}
	made := vulturev1.Turn_builder{
		Cite: c.cite(t.line), Role: t.role.Enum(), Kind: &kind,
		Time: timestamppb.New(t.time), Texts: []string{words},
	}.Build()
	return vulturev1.Event_builder{Turn: made}.Build()
}

// keyed is a turn and the key of its event.
type keyed struct {
	key  string
	turn turn
}

// keys gives each turn of a copy its key. The count at the end tells apart
// turns that are alike in everything else, and matches them across copies.
func (c *conversation) keys(turns []turn) []keyed {
	alike := map[string]int{}
	all := make([]keyed, len(turns))
	for i, t := range turns {
		stem := fmt.Sprintf("%s:%s:%s:%s:%x", platform, c.id,
			t.time.Format(stampLayout), t.role,
			t.sum)
		alike[stem]++
		all[i] = keyed{fmt.Sprintf("%s:%d", stem, alike[stem]), t}
	}
	return all
}
