// Package export writes what karl holds as a ChatGPT data export, a
// conversations.json, so that what reads one can read karl's history.
//
// Each session is a conversation, one at a time, so an export of any size
// is written. Its messages are a line, in the order the session keeps them,
// under a root with none. A message's id is made from karl's name for the
// event, so two exports of a session hold the same ids and can be joined.
//
// What the format has no place for is left out and counted under its name,
// and what is written otherwise than karl holds it is counted too. Counts
// says both. Nothing goes without being counted.
//
// The format is ChatGPT's and is not published. This writes it as it is
// understood, which is no promise that ChatGPT itself would read it.
package export
