// Package search is full text search over numbered documents, ranked by
// BM25. It keeps the newest of an inverted index in memory and the rest in
// segments on disk, and searches them as one.
// It knows nothing about where its text comes from.
//
// Text is taken to be talk about software. A run such as a path, a flag,
// a version, a cite, an address or an identifier is indexed whole, and
// also as the words inside it, so that either way of asking finds it.
//
// Words are the unit of position and of document length. A compound is an
// extra term laid over the words it covers, so indexing it does not make
// a document any longer. Ordinary words are case folded.
//
// Length is every word written, stop words too. Leaving them out made
// wordy prose look as short as a call or a list of paths, which have few
// of them, and so changed which of two lines scored higher.
//
// The tokenizer's rules, in order:
//   - a run is letters, digits, marks and the joiners . - _ / \ : @ # =
//     ? & % + ~ $ and apostrophes. Anything else ends it.
//   - sentence punctuation is cut from the ends of a run. The marks that
//     start a flag, a dot file, a path or a variable stay.
//   - words are what lies between joiners, split again at case changes. An
//     apostrophe stays between letters, and before the s of v2's.
//
// The compounds taken from a run:
//   - the whole run, with and without the marks it starts with.
//   - each piece between / \ : ? & = # and @, and an address less its
//     scheme.
//   - a dotted version such as v1.2.3, with and without the v.
//   - for a long hex hash, its first 7, 8 and 12 digits.
//   - any term or word ending in an apostrophe and s, without them.
//
// Stop words, the little English words in nearly every sentence, are not
// indexed, though their places are counted. Not and no are not among
// them.
//
// One written as a name or an acronym is meant, and is indexed: with a
// capital no sentence called for, or all in capitals, I apart. A query
// that writes it so looks for it, and so does a query of that one word
// with any capital.
//
// A query of nothing but stop words finds nothing, and a stop word in a
// loose query changes nothing. Within a compound a stop word is skipped,
// and the whole compound is indexed as ever.
//
// Stems are those of the Porter2 English stemmer. A plain word is indexed
// as written, and its stem beside it when they differ, so an unusual word
// is always found as itself.
//
// Nothing else is stemmed: not a path, flag, version, hash or identifier,
// anything with a digit, dot, slash, underscore or dash, or a word with
// letters beyond a to z.
//
// A capital that no sentence called for hints at a name, so that word is
// not stemmed. A sentence starts a text, a line, or follows . ? ! or a
// colon. Words in a query are stemmed whatever their case.
//
// A loose word finds other words of its stem too, at less weight than the
// word itself. That is a weighting and not a ranking by kind: a short
// document that only shares the stem can still beat a long one that has
// the word.
//
// Words in double quotes must be found next to each other, in that order,
// and as written: no stems, though a quoted word still matches its
// possessive. A quoted compound also matches its words written apart, so
// "go.mod" in quotes finds go mod.
//
// A stop word inside a phrase stands for any one word, so "king of the
// hill" asks for king and hill two words apart. Stop words at either end
// of a phrase ask nothing, and a phrase of nothing but stop words is
// dropped from the query: it limits nothing and finds nothing by itself.
//
// Han, hiragana and katakana are written without spaces and there is no
// dictionary here, so each character is a word and each neighbouring pair
// is a compound. Thai, Lao, Khmer and Burmese get no such care yet.
//
// There is no unicode normalisation, so a composed letter and the same
// letter built from a combining mark are different. Folding is rune by
// rune, so a sharp s does not match a double s.
//
// A query is read the same way as a document. A compound counts in full
// and its parts share a smaller weight.
//
// A hit also says how much of the query it has, which does not order a
// search. Each word or compound asked is counted by how rare it is, a
// word had only by stem at nine tenths, and a compound had only by its
// words at half of the share of them it has.
package search
