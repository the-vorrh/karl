package archive

// merging is copies of one conversation part way to being one.
type merging struct {
	// chains are what is left of each copy.
	chains [][]keyed
	// holds counts, for each key not yet taken, the copies that have it.
	holds map[string]int
	taken map[string]bool
}

// merge makes one run of the copies, each key once. A turn waits until
// every copy that has it has reached it, so that each keeps its order, and
// of those not waiting the earliest comes first.
func merge(chains [][]keyed) []keyed {
	m := &merging{
		chains: chains,
		holds:  map[string]int{},
		taken:  map[string]bool{},
	}
	for _, chain := range chains {
		for _, k := range chain {
			m.holds[k.key]++
		}
	}
	var all []keyed
	for {
		next, ok := m.next()
		if !ok {
			return all
		}
		m.taken[next.key] = true
		all = append(all, next)
	}
}

// heads is the first turn not yet taken of each copy that has one.
func (m *merging) heads() (heads []keyed) {
	for i, chain := range m.chains {
		for len(chain) > 0 && m.taken[chain[0].key] {
			chain = chain[1:]
		}
		m.chains[i] = chain
		if len(chain) > 0 {
			heads = append(heads, chain[0])
		}
	}
	return heads
}

// next chooses the turn to take. If the copies disagree on an order so that
// every head is waiting, the earliest goes anyway.
func (m *merging) next() (keyed, bool) {
	heads := m.heads()
	if len(heads) == 0 {
		return keyed{}, false
	}
	at := map[string]int{}
	for _, k := range heads {
		at[k.key]++
	}
	var ready []keyed
	for _, k := range heads {
		if at[k.key] == m.holds[k.key] {
			ready = append(ready, k)
		}
	}
	if len(ready) == 0 {
		ready = heads
	}
	return earliest(ready), true
}

// earliest picks by time, and by key when times are equal. Of one key in
// several copies it keeps the first, which is of the first path.
func earliest(all []keyed) keyed {
	best := all[0]
	for _, k := range all[1:] {
		order := k.turn.time.Compare(best.turn.time)
		if order < 0 || order == 0 && k.key < best.key {
			best = k
		}
	}
	return best
}
