// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package e2e_test

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/karl/tool"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// began is when the made up talk begins.
var began = time.Date(2031, 2, 1, 14, 0, 0, 0, time.UTC)

// office is a store and a recall where made up agents talk, a minute after
// each other, and ask for their mail.
type office struct {
	t      *testing.T
	store  *store.Store
	recall *recall.Recall
	karl   tool.Karl
	said   int
}

// opened is an office with these agents in it, each in a session of its name.
func opened(t *testing.T, names ...string) *office {
	t.Helper()
	s, err := store.Open(t.Context(), pgtest.Fresh(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	r, err := recall.Open(t.Context(), s,
		filepath.Join(t.TempDir(), "index"))
	if err != nil {
		t.Fatal(err)
	}
	o := &office{t: t, store: s, recall: r}
	o.karl = tool.Karl{Recall: r, Store: s, Zone: time.UTC,
		Desk: &tool.Desk{}, Now: func() time.Time {
			return began.Add(time.Duration(o.said+1) * time.Minute)
		}}
	kind := vulturev1.NameKind_NAME_KIND_AGENT
	for _, name := range names {
		o.put(name, began, vulturev1.Event_builder{
			Name: vulturev1.Name_builder{Kind: &kind, Text: &name}.
				Build()}.Build())
	}
	return o
}

// put adds an event to a session, at a time, and has recall read it.
func (o *office) put(session string, at time.Time, e *vulturev1.Event) {
	o.t.Helper()
	o.said++
	about := &vulturev1.Session{}
	about.SetId(session)
	_, err := o.store.Put(o.t.Context(), stream.Session{
		Key: "claude:" + session, Platform: "claude", About: about},
		[]stream.Item{{Key: "e" + strconv.Itoa(o.said), Time: at,
			Position: int64(o.said), Event: e}})
	if err == nil {
		err = o.recall.Follow(o.t.Context())
	}
	if err != nil {
		o.t.Fatal(err)
	}
}

// turn is what was said, and by whom.
func turn(role vulturev1.Role, text string) *vulturev1.Event {
	kind := vulturev1.TurnKind_TURN_KIND_PLAIN
	return vulturev1.Event_builder{Turn: vulturev1.Turn_builder{
		Role: &role, Kind: &kind, Texts: []string{text},
	}.Build()}.Build()
}

// says has an agent say something, a minute after what was last said.
func (o *office) says(session, text string) {
	o.t.Helper()
	o.put(session, o.karl.Now(), turn(vulturev1.Role_ROLE_ASSISTANT, text))
}

// types has a person say something to an agent.
func (o *office) types(session, text string) {
	o.t.Helper()
	o.put(session, o.karl.Now(), turn(vulturev1.Role_ROLE_USER, text))
}

// asks asks for mail, and does not say that it came.
func (o *office) asks(mail string) (text, receipt string) {
	o.t.Helper()
	return tool.Give(o.t.Context(), o.karl, tool.Request{Mail: mail})
}

// takes asks for mail, and says that it came.
func (o *office) takes(mail string) string {
	o.t.Helper()
	text, receipt := o.asks(mail)
	if len(text) > 4000 {
		o.t.Errorf("%d bytes for %s", len(text), mail)
	}
	if receipt != "" {
		o.comes(receipt)
	}
	return text
}

// comes gives a receipt back.
func (o *office) comes(receipt string) {
	o.t.Helper()
	err := tool.Received(o.t.Context(), o.karl, receipt)
	if err != nil {
		o.t.Error(err)
	}
}

// has checks what an answer must hold, or with a leading ! must not.
func has(t *testing.T, answer string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		absent, not := strings.CutPrefix(part, "!")
		if strings.Contains(answer, absent) == not {
			t.Errorf("wants %q: %s", part, answer)
		}
	}
}

// TestMail takes mail from start to finish: said, stored, indexed, asked for
// and received. What it does with odd ones is tested in tool, with mocks.
//
//	tests: tool.Give, tool.Received
//	behaviour: mail comes once to who it is for, though many ask at once
//	ft:id=karl.tool.e2e.mail
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestAntiLetters
//	added: 2026-12-26
func TestMail(t *testing.T) {
	t.Parallel()
	o := opened(t, "ada", "bo")
	o.says("bo", "done.\n\n$km$ada$the buffer moved")
	o.types("bo", "$km$all$main is frozen")
	o.says("bo", "$km$kelp$it grew\n$km$bo$a note to self")
	has(t, o.takes("ada"), "2 messages for ada",
		" 2031-02-01 14:03 bo «the buffer moved»\n",
		" 2031-02-01 14:04 person to all «main is frozen»",
		"!kelp", "!grew", "!$km$", "!note")
	has(t, o.takes("ada"), "no new mail for ada", "!«")
	// Another reader has its own place, and a session's id is an address.
	has(t, o.takes("bo"), "1 message for bo", "main is frozen", "!moved")
	o.says("bo", "$km$Ada$one more\n$km$0a1b2c3d$to a session\n$km$0a1b$no")
	has(t, o.takes("claude:ada"), "1 message for ada", "one more")
	o.says("0a1b2c3d4e", "hello")
	has(t, o.takes("0a1b2c3d4e"), "«to a session»", "!«no»")
	// She goes on the topic, and ten sessions of her name ask at once.
	o.says("ada", "$km$kelp$")
	for i := range 15 {
		o.says("bo", fmt.Sprintf("$km$kelp$number %d.", i))
	}
	var mu sync.Mutex
	var all strings.Builder
	var asking sync.WaitGroup
	for range 10 {
		asking.Go(func() {
			text := o.takes("ada")
			mu.Lock()
			defer mu.Unlock()
			all.WriteString(text)
		})
	}
	asking.Wait()
	for i := range 15 {
		words := fmt.Sprintf(" bo on kelp «number %d.»", i)
		if n := strings.Count(all.String(), words); n != 1 {
			t.Errorf("number %d came %d times", i, n)
		}
	}
}
