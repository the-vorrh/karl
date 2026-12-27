package generate

import (
	"fmt"
	"hash/fnv"
	"iter"
	"math/rand/v2"
	"slices"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// version goes up when the same Plan would make a different stream, so
// that what is already stored is read again.
const version = 3

// Made is a stream made to a Plan, and its answer key. It is not changed
// after New, so it can be read from several goroutines.
type Made struct {
	// plan is the plan as filled.
	plan Plan
	// sessions are laid out in advance, and their events are not.
	sessions []session
	// questions are the answer key.
	questions []Question
}

// New lays out the sessions of a plan and plants its facts.
func New(plan Plan) *Made {
	m := &Made{plan: plan.filled()}
	m.layout()
	m.plantAll()
	return m
}

// Plan is the plan as it was filled out, which the stream keeps to.
func (m *Made) Plan() Plan {
	p := m.plan
	p.Also = slices.Clone(p.Also)
	return p
}

// Sources gives each session, and then the plan's own Also. Items are made
// as they are read, and can be read again with the same result.
func (m *Made) Sources() iter.Seq2[stream.Source, error] {
	return func(yield func(stream.Source, error) bool) {
		for i := range m.sessions {
			if !yield(m.source(&m.sessions[i]), nil) {
				return
			}
		}
		for _, source := range m.plan.Also {
			if !yield(source, nil) {
				return
			}
		}
	}
}

// source is one session as a source.
func (m *Made) source(s *session) stream.Source {
	return stream.Source{
		Origin:  "/made/sessions/" + nativeID(s.n),
		Session: m.header(s),
		Stamp:   m.stamp(s),
		Items: func(yield func(stream.Item, error) bool) {
			m.items(s, func(i stream.Item) bool {
				return yield(i, nil)
			})
		},
	}
}

// header is the stream.Session of a session.
func (m *Made) header(s *session) stream.Session {
	platform := platforms[s.platform]
	return stream.Session{
		Key:      platform + ":" + nativeID(s.n),
		Platform: platform,
		About:    m.about(s),
	}
}

// about is what vulture would know of a session: a subagent names its
// parent, and a fork what it was forked from.
func (m *Made) about(s *session) *vulturev1.Session {
	b := vulturev1.Session_builder{
		Id:   new(nativeID(s.n)),
		Path: new("/made/sessions/" + nativeID(s.n)),
		Cwd:  new(m.cwd(s, 0)),
	}
	if s.parent >= 0 {
		b.ParentSession = new(nativeID(s.parent))
	}
	if s.fork >= 0 {
		b.ForkedFrom = new(nativeID(s.fork))
	}
	return b.Build()
}

// cwd is the directory a session is in, before its middle or after.
func (m *Made) cwd(s *session, half int) string {
	return "/made/" + projects[(s.n+half)%len(projects)]
}

// nativeID is the platform's id for a session.
func nativeID(n int) string {
	return fmt.Sprintf("made-session-%04d", n)
}

// stamp differs whenever the plan would make the session differ.
func (m *Made) stamp(s *session) string {
	p := m.plan
	h := fnv.New64a()
	_, _ = fmt.Fprint(h, version, p.Seed, p.From.UnixMilli(),
		p.To.UnixMilli(), p.Names, p.Sessions, p.Events, s.n)
	if p.Delivered > 0 {
		_, _ = fmt.Fprint(h, " delivered ", p.Delivered)
	}
	return fmt.Sprintf("made-%016x", h.Sum64())
}

// draw is a source of chance that depends only on the seed and the two
// numbers, so anything can be made again without what came before it.
func (m *Made) draw(a, b int) *rand.Rand {
	// #nosec G115 -- the number only feeds a seed
	high := mix(m.plan.Seed ^ mix(uint64(a)))
	// #nosec G404 G115 -- seeded, so that made-up data repeats from numbers
	return rand.New(rand.NewPCG(high, mix(uint64(b)+high)))
}

// mix scatters the bits of a number, as splitmix64 does.
func mix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}
