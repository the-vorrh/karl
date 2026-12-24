// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

//go:build !race

package main

// sessions sizes the export the share is checked on: enough work to
// measure, at a quarter of a core, and no more.
const sessions = 400

// events sizes the backup the share is checked on, in the same way.
const events = 120_000
