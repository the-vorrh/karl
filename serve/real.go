package serve

import (
	"context"
	"fmt"
	"iter"
	"path/filepath"
	"syscall"

	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/stream"
)

// both is a store and the index of it, which is all a question needs.
type both struct {
	*database
	*recall.Recall
}

// real makes the parts of a config. The database need not be up: it is
// opened when first wanted, and waited for.
func real(config Config) func(context.Context) (Parts, error) {
	db := &database{url: config.Database}
	return func(ctx context.Context) (Parts, error) {
		path := filepath.Join(config.Dir, indexName)
		// Merging stops short of the disk karl is to leave free.
		room := recall.Disk(freeAt(config.Dir), config.MinFree)
		index, err := recall.Open(ctx, db, path, room,
			recall.Sources(history(config)))
		if err != nil {
			return Parts{}, fmt.Errorf("serve: %w", err)
		}
		parts := Parts{Follower: index, Ping: db.ping,
			Release: db.release, Lapse: db.Lapse, Sentinel: db,
			Close: closing(config, index, db),
			Karl:  both{db, index}, Free: freeAt(config.Dir),
			Sizes: db.sizes, IndexBytes: index.Bytes,
			Segments: index.Segments, Rereading: index.Rereading}
		parts.Collect = func(
			ctx context.Context,
			sources iter.Seq2[stream.Source, error],

		) (collect.Report, error) {
			return collect.Run(ctx, db, sources)
		}
		parts.Listers = listers(config)
		return parts, nil
	}
}

// closing saves what the index has followed since it was last written, and
// then lets the store go. An index not saved is only followed again.
func closing(config Config, index *recall.Recall, db *database) func() {
	return func() {
		err := index.Close()
		if err != nil && config.Logger != nil {
			config.Logger.Warn("the index was not saved",
				"error", err.Error())
		}
		db.close()
	}
}

// listers makes one for each home, one for the archive and one for the
// folders of events.
func listers(config Config) []Lister {
	var all []Lister
	for _, h := range config.Homes {
		all = append(all, newHomeLister(h))
	}
	if len(config.Archives) > 0 {
		all = append(all, newArchiveLister(config.Archives))
	}
	if len(config.Events) > 0 {
		all = append(all, newEventsLister(config.Events))
	}
	return all
}

// freeAt reads the free disk where dir is, as an ordinary user has it.
func freeAt(dir string) func() (uint64, error) {
	return func() (uint64, error) {
		var fs syscall.Statfs_t
		if err := syscall.Statfs(dir, &fs); err != nil {
			return 0, err
		}
		return fs.Bavail * uint64(fs.Bsize), nil
	}
}

// Both halves together are a Karl.
var _ Karl = both{}
