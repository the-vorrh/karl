package collect

import (
	"context"
	"encoding/json"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
)

// AccountPrefix begins the name of the mark that keeps what became of one
// copy's units.
const AccountPrefix = "account:"

// accountName is that of one copy's account.
func accountName(source stream.Source) string {
	return AccountPrefix + markName(source)
}

// checked sees that the session holds what a Put was given, and keeps the
// counts for the copy's account.
func (c *collector) checked(ctx context.Context, b *batch,
	added int) error {
	if !b.accounted {
		return nil
	}
	defer measure.Stage(ctx, "check")()
	keys := distinct(b.items)
	held, err := c.store.Held(ctx, b.session.Key, keys)
	if err != nil {
		return err
	}
	b.given, b.held = b.given+int64(len(keys)), b.held+held
	b.added += int64(added)
	return nil
}

// distinct gives each key of the items once.
func distinct(items []stream.Item) []string {
	seen := make(map[string]bool, len(items))
	made := make([]string, 0, len(items))
	for _, item := range items {
		if !seen[item.Key] {
			seen[item.Key] = true
			made = append(made, item.Key)
		}
	}
	return made
}

// closing makes what is written with a copy's last items: its account,
// with what earlier parts of it gave when this read went on from them.
func (c *collector) closing(ctx context.Context, b *batch, name string,
	of func() stream.Account, again bool) (
	func(int64, int64) map[string]string, error) {
	var before stream.Account
	if !again {
		held, err := c.store.Mark(ctx, name)
		if err != nil {
			return nil, err
		}
		// One that cannot be read is begun again.
		_ = json.Unmarshal([]byte(held), &before)
	}
	keys := int64(len(distinct(b.items)))
	return func(added, held int64) map[string]string {
		now := of()
		now.Given, now.Held = b.given+keys, b.held+held
		now.Added = b.added + added
		now.Harness = b.session.Platform
		before.Add(now)
		// An account is numbers and names, which always marshal.
		body, _ := json.Marshal(before)
		return map[string]string{name: string(body)}
	}, nil
}

// last puts a source's last items together with its account.
func (c *collector) last(ctx context.Context, b *batch,
	source stream.Source) error {
	closing, err := c.closing(ctx, b, accountName(source), source.Account,
		true)
	if err != nil {
		return err
	}
	b.read()
	defer measure.Stage(ctx, "put")()
	measure.Add(ctx, "items", int64(len(b.items)))
	added, err := c.store.PutReached(ctx, b.session, b.items,
		stream.Reach{Close: closing})
	if err != nil {
		return err
	}
	c.report.Added += added
	return nil
}

// replaced writes the account of a source that was replaced whole.
//
// It follows the replacement and does not share its transaction. A stop
// between them leaves the source unmarked, so it is read and counted again.
func (c *collector) replaced(ctx context.Context, source stream.Source,
	keys map[string]bool, added int) error {
	defer measure.Stage(ctx, "check")()
	all := make([]string, 0, len(keys))
	for key := range keys {
		all = append(all, key)
	}
	held, err := c.store.Held(ctx, source.Session.Key, all)
	if err != nil {
		return err
	}
	now := source.Account()
	now.Harness = source.Session.Platform
	now.Given, now.Held = int64(len(all)), held
	now.Added = int64(added)
	// An account is numbers and names, which always marshal.
	body, _ := json.Marshal(now)
	return c.store.SetMark(ctx, accountName(source), string(body))
}
