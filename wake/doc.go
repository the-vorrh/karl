// Package wake writes the page an agent reads as it comes back: what the
// person said, the agent's own last words, and the files it wrote.
//
// Nothing is written ahead of time. The page is made from the transcripts
// when it is asked for, so it is never older than what karl has read. It
// quotes and does not sum up: no model is asked, and what is still open is
// for the agent to tell from the words.
package wake
