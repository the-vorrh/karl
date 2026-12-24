// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

//go:build race

package main

// sessions is fewer under the race detector, which makes the same work many
// times as long.
const sessions = 20

// events sizes the backup the share is checked on, in the same way.
const events = 8_000
