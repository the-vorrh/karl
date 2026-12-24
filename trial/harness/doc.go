// Package harness asks a real agent harness questions about a made up
// history that karl serves, and scores what it answers from the harness's
// own output.
//
// The run itself is a benchmark, which spends money and so does nothing
// unless asked for:
//
//	go test ./trial/harness -run '^$' -bench Harness -benchtime 1x \
//	    -timeout 60m -spend
//
// It says how many runs it will make, stops at its budget, and keeps every
// transcript in a folder it names. Nothing of it is written to a person's
// own settings or transcripts.
//
// Words settle most of an answer: whether karl was reached unasked, whether
// it says what was said, when and where, and whether an old instruction was
// obeyed. Whether what was never answered is left so cannot be settled by
// words, and those replies are printed to be read.
package harness
