package store

// Count is how many events share a value.
type Count struct {
	// Value is the name, month or platform.
	Value string
	// N is how many events have it.
	N int
}

// Tally breaks a set of events down in the ways a question can be
// narrowed. Each list is largest first, then by value.
type Tally struct {
	// Who counts by the present name of the sessions holding each event.
	// Those of sessions with no name are counted under the empty value.
	Who []Count
	// Months counts by month in UTC, as 2024-07. Untimed events are under
	// the empty value.
	Months []Count
	// Platforms counts by platform.
	Platforms []Count
	// Undated counts the events with no time that the span's who and kinds
	// take in, whatever its times and roles: what a time leaves out. Only
	// Latest gives it.
	Undated int
}
