package recall

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"github.com/the-vorrh/karl/internal/shell"
	"github.com/the-vorrh/karl/store"
)

// A lookup is a call that only looks into history: karl's tool and verbs,
// and reads of transcripts, exports and karl's own data, and nothing else.
//
// Answers leave them out unless asked, so that a question is not answered
// with its asking. In doubt a call is not one: better some noise than an
// act that is hidden.

// usual are the folders harnesses are known to keep their sessions in,
// wherever a home is.
var usual = []string{
	".claude/projects", ".codex/sessions", ".codex/archived_sessions",
	".codex/history.jsonl", ".gemini/tmp", ".gemini/antigravity-cli",
	".local/share/opencode", ".local/share/crush", ".crush",
}

// inSources reports whether a path, cleaned, is in one of the usual folders or
// one of those given.
func inSources(p string, folders []string) bool {
	held := "/" + p + "/"
	// Among its transcripts Claude Code keeps notes agents live by, and
	// reading those is no look into history.
	_, under, projects := strings.Cut(held, "/.claude/projects/")
	if projects && strings.Contains("/"+under, "/memory/") {
		return false
	}
	for _, u := range usual {
		if strings.Contains(held, "/"+u+"/") {
			return true
		}
	}
	return slices.ContainsFunc(folders, func(f string) bool {
		return p == f || strings.HasPrefix(p, f+"/")
	})
}

// rooted reports whether a path says where it is, from the root or a home.
func rooted(p string) bool {
	return strings.HasPrefix(p, "/") || p == "~" ||
		strings.HasPrefix(p, "~/")
}

// readFrom reads a path from a folder. It stays as far from the root as it was
// when the folder is not known.
func readFrom(folder, p string) string {
	if rooted(p) || folder == "" {
		return path.Clean(p)
	}
	return path.Join(folder, p)
}

// reading is what a call reads, as far as the call itself says.
type reading struct {
	// karl says it asks karl.
	karl bool
	// targets are the paths it reads, those not whole being from the
	// folder the call was made in.
	targets []string
}

// in reports whether a call reading this, made in a folder, is a lookup.
func (r reading) in(folder string, sources []string) bool {
	for _, target := range r.targets {
		p := readFrom(folder, target)
		if !rooted(p) || !inSources(p, sources) {
			return false
		}
	}
	return r.karl || len(r.targets) > 0
}

// readers are the tools that only read, by the last part of their names.
var readers = []string{
	"read", "grep", "glob", "ls", "view", "list", "notebookread",
	"read_file", "read_many_files", "list_directory",
	"search_file_content", "view_file", "grep_search", "find_by_name",
	"list_dir",
}

// searchers are those of the readers that read the folder they are in when
// no path is given.
var searchers = []string{
	"grep", "glob", "ls", "list", "search_file_content", "grep_search",
}

// shells are the tools that run a line of shell.
var shells = []string{
	"bash", "shell", "exec_command", "run_shell_command", "run_command",
	"shell_command", "local_shell", "unified_exec",
}

// karlFields are the fields of a request of karl's tool.
var karlFields = []string{
	"find", "who", "from", "to", "by", "all", "pull", "around", "file",
	"tool", "lookups",
}

// karlTool reports whether a call is of karl's tool, by whatever name its
// server was given.
func karlTool(tool string, args map[string]any) bool {
	before, found := strings.CutSuffix(tool, "karl")
	if !found || before != "" &&
		!strings.ContainsRune("_.:/", rune(before[len(before)-1])) {
		return false
	}
	for key := range args {
		if !slices.Contains(karlFields, key) {
			return false
		}
	}
	return true
}

// looking reads what a call of a tool with these arguments reads. ok is
// false when it does more than read, or may.
func looking(tool string, tree any) (r reading, ok bool) {
	args, isArgs := tree.(map[string]any)
	if !isArgs {
		return r, false
	}
	if karlTool(tool, args) {
		return reading{karl: true}, true
	}
	name := strings.ToLower(tool[strings.LastIndex(tool, "__")+1:])
	name = strings.TrimPrefix(name, "_")
	switch {
	case slices.Contains(shells, name):
		r, ok = ran(args)
		// Some say apart where the line is run.
		for _, key := range []string{"directory", "dir_path"} {
			if folder, said := args[key].(string); said {
				for i := range r.targets {
					target := r.targets[i]
					r.targets[i] = readFrom(folder, target)
				}
			}
		}
		return r, ok
	case slices.Contains(readers, name):
		return read(name, args)
	}
	return r, false
}

// read is what a tool that only reads is given to read.
func read(name string, args map[string]any) (r reading, ok bool) {
	for key, value := range args {
		last := lastWord(key)
		pattern := name == "glob" || name == "find_by_name"
		switch {
		case slices.Contains(subjects, last) || last == "dir" ||
			last == "directory":
		case pattern && last == "pattern":
			// A pattern of file names is a path when it is whole.
			if s, is := value.(string); !is || !rooted(s) {
				continue
			}
		default:
			continue
		}
		each, many := value.([]any)
		if !many {
			each = []any{value}
		}
		for _, v := range each {
			s, is := v.(string)
			if !is {
				return reading{}, false
			}
			r.targets = append(r.targets, s)
		}
	}
	if len(r.targets) == 0 && slices.Contains(searchers, name) {
		r.targets = []string{"."}
	}
	return r, true
}

// ran is what the line a shell tool is given reads.
func ran(args map[string]any) (reading, bool) {
	for key, value := range args {
		switch strings.ToLower(key) {
		case "command", "cmd", "script", "commandline":
		default:
			continue
		}
		if line, is := value.(string); is {
			commands, ok := shell.Commands(line)
			return lineReads(commands, ok)
		}
		// A program and its arguments, which may be a shell's line.
		each, _ := value.([]any)
		words := make([]string, len(each))
		for i, v := range each {
			words[i], _ = v.(string)
		}
		if len(words) == 3 && asLine(words) {
			commands, ok := shell.Commands(words[2])
			return lineReads(commands, ok)
		}
		one := []shell.Command{{Words: words}}
		return lineReads(one, len(words) > 0)
	}
	return reading{}, false
}

// asLine reports whether a program and its arguments are a shell given a
// line to run.
func asLine(words []string) bool {
	return slices.Contains(lineShells, path.Base(words[0])) &&
		(words[1] == "-c" || words[1] == "-lc")
}

// lineShells run a line given to them.
var lineShells = []string{"bash", "sh", "zsh"}

// verbs are karl's own that only look.
var verbs = []string{"find", "pull", "file", "state", "slow", "stats"}

// lineReads is what the commands of a line read, when each only reads.
func lineReads(commands []shell.Command, ok bool) (r reading, all bool) {
	if !ok {
		return reading{}, false
	}
	folder := ""
	for i, c := range commands {
		program := c.Words[0]
		if strings.Contains(program, "/") && !path.IsAbs(program) {
			return reading{}, false
		}
		switch program = path.Base(program); program {
		case "cd":
			// In a pipe it moves nothing that comes after.
			alone := !c.Piped
			if i+1 < len(commands) && commands[i+1].Piped {
				alone = false
			}
			if !alone || len(c.Words) != 2 {
				return reading{}, false
			}
			to := c.Words[1]
			if to == "-" {
				return reading{}, false
			}
			folder = readFrom(folder, to)
		case "karl":
			verb := ""
			if len(c.Words) > 1 {
				verb = c.Words[1]
			}
			if !slices.Contains(verbs, verb) {
				return reading{}, false
			}
			r.karl = true
		default:
			targets, only := reads(program, c.Words[1:], c.Piped)
			if !only {
				return reading{}, false
			}
			for _, target := range targets {
				p := readFrom(folder, target)
				r.targets = append(r.targets, p)
			}
		}
	}
	return r, true
}

// folderOf is the folder a call was made in: what the call says, read from
// where its session was then, or empty when neither is known.
func (st *state) folderOf(s store.Stored, said string) string {
	folder := ""
	if len(s.Held) > 0 {
		held := homeHeld(s.Held)
		folder = held.Session.About.GetCwd()
		n, known := st.numbers[held.Session.Key]
		if known {
			at := caller{position: held.Position}
			folder = cmp.Or(st.paths.where(at, n), folder)
		}
	}
	if said != "" {
		folder = readFrom(folder, said)
	}
	return folder
}

// Sources has calls that only read these folders, besides those harnesses
// are known to keep their sessions in, taken as looking into history.
func Sources(folders []string) Option {
	return func(r *Recall) {
		for _, folder := range folders {
			if folder != "" {
				clean := path.Clean(folder)
				r.sources = append(r.sources, clean)
			}
		}
	}
}
