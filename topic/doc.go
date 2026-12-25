// Package topic finds how far a talk stays on its subject, by the words it
// is made of and the time between them.
//
// It starts at one exchange and steps outward, each way on its own. A step
// is kept while the exchange shares enough words with the first and the last
// few kept, so a talk that drifts is followed, though not anywhere at all.
//
// Words count by how rare they are in what is looked at: one in every
// exchange tells nothing. The longer the silence before an exchange, the
// more it has to share.
//
// Two that fall short in a row end it, so that one aside does not. Asking
// for wider asks for less in common, and takes a few more on each side
// whatever they say.
//
// This is TextTiling's idea, of Hearst, grown from a point instead of cut
// over a whole text. No model is asked, and the same talk gives the same
// answer.
package topic
