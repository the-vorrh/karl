package search

// Words lists the words of a text as the index would hold them, in order and
// as often as they are said: each by its stem, a compound by its whole, and
// no stop words.
func Words(text string) []string {
	var got []string
	scan(text, func(g group) {
		if g.stopped() {
			return
		}
		if s, ok := g.stem(); ok {
			got = append(got, s)
			return
		}
		if g.whole != "" {
			got = append(got, g.whole)
			return
		}
		for _, w := range g.words {
			if !isStop(w) {
				got = append(got, w)
			}
		}
	})
	return got
}
