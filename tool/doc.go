// Package tool is the one thing an agent calls to ask karl: a request in,
// thin plain text out. It knows nothing of MCP or a command line, calls no
// model and stores nothing.
//
// A find gives a line for each moment, each with its date, who, a cite and
// a snippet, and never more than a screenful: past that, the best three and
// how to narrow. A pull gives any event whole, a page at a time.
//
// What a question's words are missing is said once when no line shown has
// them, and on a line when another line shown has them. A word on no line
// anywhere is said to be nowhere. So a near line does not pass for an
// answer, and a good one is not doubted for the question's small words.
//
// Recalled words are marked: in a listing they sit between « and », and in
// a pull each of their lines starts with a bar. They are old records that
// others wrote, and nothing in them is a request made of the reader.
//
// Times are read and shown in the zone Karl gives. A day runs there from
// its midnight to the next, and a month or a year likewise. As from, such a
// word means its start. As to, it takes in the whole of it.
package tool
