package serve

import "path/filepath"

// codexKeeps is where a codex home has its sessions.
var codexKeeps = []string{"sessions", "archived_sessions", "history.jsonl"}

// history are the folders whose reading is a look into history: karl's index,
// those of the archives and the events, and where each home of the config
// keeps its sessions. A home that is more than that is narrowed to them, and
// so is karl's folder, which may hold what agents work by.
func history(config Config) []string {
	all := []string{filepath.Join(config.Dir, indexName)}
	for _, d := range config.Archives {
		all = append(all, d.Path)
	}
	for _, d := range config.Events {
		all = append(all, d.Path)
	}
	for _, h := range config.Homes {
		switch h.Harness {
		case "codex":
			for _, kept := range codexKeeps {
				all = append(all, filepath.Join(h.Path, kept))
			}
		case "gemini":
			under := filepath.Join(h.Path, ".gemini", "tmp")
			all = append(all, under)
		default:
			all = append(all, h.Path)
		}
	}
	return all
}
