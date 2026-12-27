// Package client is what karl's verbs ask of a running karl, which
// serve.Client does, so that they can be tested against a mock.
package client

import (
	"context"

	"github.com/the-vorrh/karl/serve"
)

//go:generate -command mock go tool mockgen -package clientmock
//go:generate mock -destination clientmock/client.go . Karl

// Karl is a running karl, asked over its socket.
type Karl interface {
	Ask(ctx context.Context, request []byte) (serve.Reply, error)
	Received(ctx context.Context, receipt string) error
	Status(ctx context.Context) (serve.Status, error)
	Update(ctx context.Context) (serve.Came, error)
	Slow(ctx context.Context, hours, limit int) (serve.Slow, error)
	Stats(ctx context.Context) (serve.Stats, error)
}

// Dial makes a client of the karl in a folder, saying who asks.
type Dial func(dir, harness string) Karl

// serve's client is one.
var _ Karl = (*serve.Client)(nil)
