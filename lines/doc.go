// Package lines reads folders of vulture events kept as JSON lines, a file
// for each conversation, and gives each as a stream of those events.
//
// The first line of a file is {"session": ...}, vulture's Session as
// protojson, and each line after it {"event": ...}, one of its Events.
// Anything else on a line is whoever wrote it, and is passed over. Files
// are named for .jsonl; a folder may hold others.
//
// Every event is given, of every branch, in the order of the file. An event
// with no time has its record's, or else the last one before it. A turn that
// was hidden or put in is kept like any other.
//
// An event's key is made of the platform, the conversation, the id of the
// message it cites, which case of event it is, and its place among those of
// that case on that message.
//
// What it says is left out: a later export, or a better reading, may say a
// message otherwise. It is the same message, and takes the old one's place.
//
// Each source is Whole, and its stamp is made from its file's bytes. A file
// is read a line at a time, and no more than a line of it is held. One that
// cannot be read fails its source, by file and line, never quoting a word.
//
// The copies of a conversation are one source, as an archive's are, and a
// session's key is platform:id as there. So a conversation given this way
// takes the place of the same one from an archive, and should not be given
// both ways at once.
package lines
