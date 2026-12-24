// Package serve is the one karl process on a machine. It keeps the database
// current, keeps the search index, and answers over a unix socket in karl's
// own folder. It is a library: whoever runs it gives it its config and a
// logger, and calls Start and Stop.
//
// Start returns at once and the work goes on behind it. Stop ends that work
// and can be called under a deadline: a write to the store is all or
// nothing, the index is renamed into place, and a source is marked only once
// it is stored, so the next run goes on from where this one was.
//
// Nothing is read that the Config does not name. Whoever can open the folder
// can ask. Words are never logged: the log has origins, counts and errors.
//
// Below a set amount of free disk nothing more is collected, and questions
// are still answered.
package serve
