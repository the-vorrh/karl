package search

import (
	"slices"
	"strings"

	"github.com/the-vorrh/karl/search/segment"
)

// Joins says how the dictionaries of words are joined when segments are
// merged.
func Joins() map[string]segment.Join {
	return map[string]segment.Join{
		termsName: joinTerms,
		stemsName: joinStems,
	}
}

// joinTerms joins the postings of one term, source after source.
func joinTerms(dst []byte, held []segment.Held) []byte {
	var p postings
	for _, h := range held {
		docs, last, list := splitEntry(h.Value)
		if h.Each == nil {
			p.follow(list, h.Base, docs, last)
			continue
		}
		c := cursor{rest: list}
		for c.next() {
			if n := h.Of(c.doc); n != segment.Gone {
				p.put(n, c.count, c.raw)
			}
		}
		c.whole()
	}
	if p.docs == 0 {
		return dst
	}
	return appendEntry(dst, uint64(p.docs), uint64(p.last), p.buf)
}

// follow adds a list whose documents all stay, numbered from base, the
// last of them as last. Only its first entry has to be written again,
// since each of the others is told from the one before it.
func (p *postings) follow(list []byte, base uint32, docs, last uint64) {
	c := cursor{rest: list}
	if !c.next() {
		c.whole()
		return
	}
	p.put(base+segment.Number32(c.doc), c.count, c.raw)
	// The rest are copied as they are.
	p.buf = append(p.buf, c.rest...)
	p.docs += segment.Number32(docs) - 1
	p.last = base + segment.Number32(last)
}

// joinStems joins the words of one stem.
func joinStems(dst []byte, held []segment.Held) []byte {
	var words []string
	for _, h := range held {
		words = append(words, strings.Split(string(h.Value), "\x00")...)
	}
	slices.Sort(words)
	return append(dst, strings.Join(slices.Compact(words), "\x00")...)
}
