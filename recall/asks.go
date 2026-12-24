package recall

import (
	"slices"
	"strings"
	"unicode"
)

// Words that only ask go after words that tell, when the two match alike:
// a question must not stand above its answer.

// asking are words a question begins with that has no mark.
var asking = []string{
	"am", "are", "can", "could", "did", "do", "does", "had", "has", "have",
	"how", "is", "may", "should", "was", "were", "what", "when", "where",
	"which", "who", "why", "will", "would",
}

// onlyAsks reports whether every sentence of some words is a question: it
// ends with a question mark, or has no mark and begins as one does.
func onlyAsks(words string) bool {
	found := false
	for {
		end := strings.IndexAny(words, ".?!\n")
		for end >= 0 && end+1 < len(words) && words[end] == '.' &&
			!unicode.IsSpace(rune(words[end+1])) {
			// A full stop inside a word, as in a file's name.
			next := strings.IndexAny(words[end+1:], ".?!\n")
			if next < 0 {
				end = -1
				break
			}
			end += 1 + next
		}
		sentence, mark := words, byte(0)
		if end >= 0 {
			sentence, mark = words[:end], words[end]
		}
		first, _, _ := strings.Cut(strings.TrimSpace(sentence), " ")
		switch {
		case first == "":
		case mark == '?' ||
			(mark == 0 || mark == '\n') &&
				slices.Contains(asking, strings.ToLower(first)):
			found = true
		default:
			return false
		}
		if end < 0 {
			return found
		}
		words = words[end+1:]
	}
}
