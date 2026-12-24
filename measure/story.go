package measure

import (
	"maps"
	"time"
)

// Part is a stage of a story: its time in all, and how often it ran.
type Part struct {
	// Name is the stage's.
	Name string `json:"name"`
	// Took is its time, all its runs together.
	Took time.Duration `json:"took"`
	// Times is how often it ran.
	Times int `json:"times"`
}

// Story is the whole of one operation, as a slow one is kept.
type Story struct {
	// Name is the operation's.
	Name string `json:"name"`
	// At is when it began.
	At time.Time `json:"at"`
	// Took is how long it ran.
	Took time.Duration `json:"took"`
	// Failed says it ended in an error.
	Failed bool `json:"failed,omitempty"`
	// Tags divide it, as by platform.
	Tags map[string]string `json:"tags,omitempty"`
	// Stages are its parts, and those of the operations within it.
	Stages []Part `json:"stages,omitempty"`
	// Counts are what it went through and gave back.
	Counts map[string]int64 `json:"counts,omitempty"`
	// Notes tell what was asked.
	Notes map[string]string `json:"notes,omitempty"`
	// kept says it was over its limit, and has been handed over.
	kept bool
}

// addPart adds a part to the one of its name, or appends it.
func addPart(parts []Part, p Part) []Part {
	for i := range parts {
		if parts[i].Name == p.Name {
			parts[i].Took += p.Took
			parts[i].Times += p.Times
			return parts
		}
	}
	return append(parts, p)
}

// count adds to one of the operation's counts.
func (o *op) count(name string, n int64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.story.Counts == nil {
		o.story.Counts = map[string]int64{}
	}
	o.story.Counts[name] += n
}

// set writes a value into one of the story's maps.
func (o *op) set(to *map[string]string, name, value string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if *to == nil {
		*to = map[string]string{}
	}
	(*to)[name] = value
}

// tags are a copy of those the operation passes to one begun within it.
func (o *op) tags() map[string]string {
	o.mu.Lock()
	defer o.mu.Unlock()
	passed := maps.Clone(o.story.Tags)
	for name := range o.alone {
		delete(passed, name)
	}
	return passed
}

// end reports the operation, and hands it to what it is part of. One that
// is part of nothing is judged for keeping.
func (o *op) end(failed bool) {
	o.mu.Lock()
	story := o.story
	story.Name, story.At, story.Failed = o.name, o.start, failed
	story.Took = o.g.set.Now().Sub(o.start)
	inner := o.inner
	o.mu.Unlock()
	o.g.report(story)
	if o.parent != nil {
		o.parent.adopt(story, inner)
		return
	}
	story.Stages = append(story.Stages, inner...)
	o.g.judge(story)
}

// adopt takes into a story what one of its operations went through and
// noted. The times stay with that operation; only the story lists them.
func (o *op) adopt(child Story, inner []Part) {
	for name, n := range child.Counts {
		o.count(name, n)
	}
	for name, value := range child.Notes {
		o.set(&o.story.Notes, name, value)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.inner = addPart(o.inner, Part{child.Name, child.Took, 1})
	for _, p := range append(child.Stages, inner...) {
		p.Name = child.Name + "/" + p.Name
		o.inner = addPart(o.inner, p)
	}
}

// report sends an operation's times and counts to the scope.
func (g *Gatherer) report(s Story) {
	scope := g.set.Scope
	if len(s.Tags) > 0 {
		scope = scope.Tagged(s.Tags)
	}
	scope.Histogram(s.Name, Buckets).RecordDuration(s.Took)
	if s.Failed {
		scope.Counter(s.Name + ":failed").Inc(1)
	}
	for _, p := range s.Stages {
		stage := s.Name + "/" + p.Name
		scope.Histogram(stage, Buckets).RecordDuration(p.Took)
	}
	for name, n := range s.Counts {
		scope.Counter(s.Name + ":" + name).Inc(n)
	}
}

// limit is how long an operation may take before it is slow.
func (g *Gatherer) limit(name string) time.Duration {
	for _, from := range []map[string]time.Duration{g.set.Limits, limits} {
		if d, ok := from[name]; ok {
			return d
		}
	}
	return usual
}

// judge keeps a story that is over its limit, and watches for the slowest
// of each operation in each hour.
func (g *Gatherer) judge(s Story) {
	if s.Took >= g.limit(s.Name) {
		g.set.Keep(s)
		s.kept = true
	}
	g.mu.Lock()
	due := g.roll(s.At)
	if worst, seen := g.worst[s.Name]; !seen || s.Took > worst.Took {
		g.worst[s.Name] = s
	}
	g.mu.Unlock()
	for _, d := range due {
		g.set.Keep(d)
	}
}

// roll empties the slowest once at lies in a later hour than theirs, and
// returns those not already kept. The caller holds the lock.
func (g *Gatherer) roll(at time.Time) (due []Story) {
	hour := at.Truncate(time.Hour)
	if !hour.After(g.hour) {
		return nil
	}
	for _, s := range g.worst {
		if !s.kept {
			due = append(due, s)
		}
	}
	clear(g.worst)
	g.hour = hour
	return due
}

// Flush keeps the slowest of an hour that has passed by now. Call it now
// and then, and at the end with a time past the hour.
func (g *Gatherer) Flush(now time.Time) {
	g.mu.Lock()
	due := g.roll(now)
	g.mu.Unlock()
	for _, d := range due {
		g.set.Keep(d)
	}
}

// Worst gives the slowest of each operation so far this hour, of those not
// already kept as slow, so that a reader need not wait for the hour to end.
func (g *Gatherer) Worst() []Story {
	g.mu.Lock()
	defer g.mu.Unlock()
	var all []Story
	for _, s := range g.worst {
		if !s.kept {
			all = append(all, clean(s))
		}
	}
	return all
}
