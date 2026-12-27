package main

// What karl is told, in ~/.config/karl/config, which puzzlemouth reads.
//
// puzzlemouth reads a tool's config just before a verb runs, and hands it
// to that verb alone. The service needs its port as the tool is built, and
// its hooks are handed no settings. So a second tool, of one verb, reads
// the same config at the start. Nothing is read by any other means.

import (
	"errors"
	"io"
	"io/fs"
	"strings"

	"github.com/the-vorrh/karl/archive"
	"github.com/the-vorrh/karl/lines"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/puzzlemouth/config"
	"github.com/the-vorrh/puzzlemouth/pzm"
)

const (
	// defaultPort is the loopback port of the service's controls.
	defaultPort = 7411
	// defaultMemory is the MB of memory karl keeps within unless told,
	// and megabyte what memory-mb counts.
	defaultMemory = 80
	megabyte      = 1 << 20
	// gigabyte is what min-free-gb counts.
	gigabyte = 1_000_000_000
	// file is where settings are, as a refusal names it.
	file = "~/.config/karl/config"
)

// settings are karl's. Nothing has a default that points anywhere.
type settings struct {
	Dir      string     `config:"dir,1" help:"karl's folder, for its socket"`
	Database string     `config:"database,1" help:"the url of karl's database"`
	Port     int        `config:"port,1" help:"the port of the service controls"`
	MinFree  int        `config:"min-free-gb,1" help:"GB of disk to leave free"`
	MemoryMB int        `config:"memory-mb,1" help:"MB of memory to keep within"`
	Homes    []home     `config:"home,2" help:"a harness and its sessions"`
	Archives []archived `config:"archive,2" help:"a name and its directory"`
	Events   []evented  `config:"events,2" help:"a platform and a folder"`
	// BackupKeys are public keys of age's that a backup is written to.
	BackupKeys []string `config:"backup-key,1" help:"a public key of age's"`
	Person     string   `config:"person,1" help:"what the person is called"`
	// Known are the types, and losses, that raise no alarm.
	Known []known `config:"known,2" help:"a harness and what is known of"`
}

// home is one line naming a harness and where it keeps its sessions.
type home struct{ harness, path string }

// SetLine reads the line.
func (h *home) SetLine(line config.Line) error {
	words := line.Words()
	h.harness, h.path = words[0], words[1]
	return nil
}

// archived is one line naming an agent and its directory of conversations.
type archived struct{ name, path string }

// SetLine reads the line.
func (k *archived) SetLine(line config.Line) error {
	words := line.Words()
	k.name, k.path = words[0], words[1]
	return nil
}

// evented is one line naming a platform and a folder of its conversations,
// kept as events a line each.
type evented struct{ platform, path string }

// SetLine reads the line.
func (e *evented) SetLine(line config.Line) error {
	words := line.Words()
	e.platform, e.path = words[0], words[1]
	return nil
}

// known is one line naming a harness and something it writes that the
// person knows of: a type, over-cap, or jump: and a kind.
type known struct{ harness, what string }

// SetLine reads the line.
func (k *known) SetLine(line config.Line) error {
	words := line.Words()
	k.harness, k.what = words[0], words[1]
	return nil
}

// defaults are the settings of an empty config.
func defaults() settings {
	return settings{Port: defaultPort, MemoryMB: defaultMemory}
}

// readSettings reads karl's config from files, or from the home directory
// when files is nil.
func readSettings(files fs.FS) (settings, error) {
	got := defaults()
	reader := pzm.NewTool("karl", "reads karl's settings", pzm.BuildInfo{})
	get := pzm.Configure(reader, defaults)
	reader.Declare(pzm.NewCommand("read", "reads the settings", "# read",
		"Example_read", quiet, func(call pzm.Call) error {
			got = get(call)
			return nil
		}))
	var why strings.Builder
	in := pzm.NewInvocation(nil, io.Discard, &why)
	if files != nil {
		in = in.WithConfig(files)
	}
	if reader.Invoke([]string{"read"}, in) != 0 {
		return defaults(), errors.New(strings.TrimSpace(why.String()))
	}
	return got, nil
}

// port is the port the service takes, the usual one when that set is none.
func (s settings) port() uint16 {
	if s.Port < 1 || s.Port > 65535 {
		return defaultPort
	}
	return uint16(s.Port)
}

// missing refuses settings that the service cannot run on, saying which
// are not set.
func (s settings) missing() error {
	var unset []string
	for name, is := range map[string]bool{
		"dir": s.Dir == "", "database": s.Database == "",
		"min-free-gb": s.MinFree <= 0,
		"home, archive or events": len(s.Homes)+len(s.Archives)+
			len(s.Events) == 0,
	} {
		if is {
			unset = append(unset, name)
		}
	}
	if len(unset) > 0 {
		return errors.New("not set in " + file + ": " + ordered(unset))
	}
	if int(s.port()) != s.Port {
		return errors.New("port in " + file + " is not a port")
	}
	return nil
}

// serve is the server's config.
func (s settings) serve() serve.Config {
	c := serve.Config{Dir: s.Dir, Database: s.Database,
		MinFree:     uint64(max(s.MinFree, 0)) * gigabyte,
		MemoryLimit: uint64(max(s.MemoryMB, 0)) * megabyte}
	for _, h := range s.Homes {
		c.Homes = append(c.Homes,
			serve.Home{Harness: h.harness, Path: h.path})
	}
	for _, k := range s.Archives {
		c.Archives = append(c.Archives,
			archive.Dir{Name: k.name, Path: k.path})
	}
	for _, e := range s.Events {
		c.Events = append(c.Events,
			lines.Dir{Platform: e.platform, Path: e.path})
	}
	c.Known = map[string]bool{}
	for _, k := range s.Known {
		c.Known[k.harness+" "+k.what] = true
	}
	return c
}
