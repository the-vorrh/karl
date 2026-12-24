package segment

// What to merge is chosen by size. Segments are in classes, each the fan
// times the size of the one below, and when as many of one class as the fan
// lie with none bigger between them, they become one, with any smaller ones
// among them.
//
// So there are few segments, and each document is rewritten
// about once a class.

// Policy says which segments to merge.
type Policy struct {
	// Fan is how many of a class become one.
	Fan int
	// Unit is the size below which a segment is of the lowest class, and
	// Cap the most a merged one may be.
	Unit, Cap int64
}

// class is how many times over a size is the fan times the unit.
func (p Policy) class(size int64) int {
	n := 0
	for limit := p.Unit; size >= limit && limit < p.Cap; n++ {
		limit *= int64(p.Fan)
	}
	return n
}

// Plan chooses neighbours to merge of segments of these sizes, in order:
// those from the first up to but not including the second. There is none
// when ok is false.
func (p Policy) Plan(sizes []int64) (from, to int, ok bool) {
	for c := range p.class(p.Cap) + 1 {
		run, peers := 0, 0
		for i, size := range sizes {
			of := p.class(size)
			if of > c {
				run, peers = 0, 0
				continue
			}
			run++
			if of == c {
				peers++
			}
			if peers < p.Fan {
				continue
			}
			if from, to, ok = p.fit(sizes, i+1-run, i+1); ok {
				return from, to, true
			}
		}
	}
	return 0, 0, false
}

// fit takes the first of a run that together are within the cap, which
// must be two at least.
func (p Policy) fit(sizes []int64, from, end int) (int, int, bool) {
	for ; from+1 < end; from++ {
		total, to := int64(0), from
		for to < end && total+sizes[to] <= p.Cap {
			total += sizes[to]
			to++
		}
		if to-from >= 2 {
			return from, to, true
		}
	}
	return 0, 0, false
}
