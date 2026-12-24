// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package main

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

// read reads a config of these lines.
func read(lines ...string) (settings, error) {
	text := strings.Join(lines, "\n") + "\n"
	return readSettings(fstest.MapFS{
		"karl/config": {Data: []byte(text)}})
}

// TestSettingsAreRead reads every key.
//
//	tests: readSettings, settings.serve, settings.missing
//	behaviour: reads each setting and makes the server's config of them
//	ft:id=karl.cmd.settings.read
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestSettingsAreRead(t *testing.T) {
	t.Parallel()
	set, err := read("# made up", "dir /k", "database postgres:///k",
		"port 7000", "min-free-gb 2", "home claude /p", "home codex /c",
		"archive ada /a", "events chatgpt /e", "person quill")
	if err != nil || set.missing() != nil || set.port() != 7000 ||
		set.Person != "quill" {
		t.Fatalf("got %+v, %v, %v", set, err, set.missing())
	}
	c := set.serve()
	if c.MemoryLimit != 80<<20 {
		t.Error("kept within", c.MemoryLimit)
	}
	within, err := read("memory-mb 120")
	if err != nil || within.serve().MemoryLimit != 120<<20 {
		t.Error("told 120:", within.serve().MemoryLimit, err)
	}
	free, err := read("memory-mb 0")
	if err != nil || free.serve().MemoryLimit != 0 {
		t.Error("told no limit:", free.serve().MemoryLimit, err)
	}
	got := fmt.Sprintln(c.Dir, c.Database, c.MinFree, c.Homes, c.Archives,
		c.Events)
	const want = "/k postgres:///k 2000000000 [{claude /p} {codex /c}] " +
		"[{/a ada}] [{chatgpt /e}]\n"
	if got != want {
		t.Errorf("made %q", got)
	}
}

// TestSettingsThatAreNotThere says which the service lacks, refuses a port
// that is none, and a line it does not know.
//
//	tests: readSettings, settings.missing, settings.port
//	behaviour: names each setting not set, and the line that is wrong
//	anti-test of: TestSettingsAreRead
//	ft:id=karl.cmd.settings.missing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestSettingsThatAreNotThere(t *testing.T) {
	t.Parallel()
	none, err := readSettings(fstest.MapFS{})
	want := "not set in ~/.config/karl/config: database, dir, " +
		"home, archive or events, min-free-gb"
	if err != nil || none.missing().Error() != want {
		t.Errorf("nothing set gave %v, %v", err, none.missing())
	}
	far, err := read("dir /k", "database x", "min-free-gb 1",
		"archive a /a", "port 70000")
	if err != nil || far.port() != defaultPort || far.missing() == nil {
		t.Errorf("a port too high gave %v, %v", err, far.missing())
	}
	// One thing unset is enough, one of each source is enough, and the
	// ports are 1 to 65535.
	enough := settings{Dir: "/k", Database: "d", MinFree: 1,
		Homes: []home{{}}, Events: []evented{{}}}
	for port, ok := range map[int]bool{1: true, 65535: true, 65536: false,
		65536 + defaultPort: false} {
		enough.Port = port
		if (enough.missing() == nil) != ok {
			t.Error(port, enough.missing())
		}
	}
	enough.Database = ""
	if enough.missing() == nil {
		t.Error("nothing was missed with no database")
	}
	for line, want := range map[string]string{
		"colour red":   "karl/config:2: colour",
		"home claude":  "karl/config:2: home",
		"events /e":    "karl/config:2: events",
		"port several": "karl/config:2: port",
	} {
		got, err := read("dir /k", line)
		if err == nil || !strings.Contains(err.Error(), want) ||
			got.Dir != "" {
			t.Errorf("%q gave %+v, %v", line, got, err)
		}
	}
}
