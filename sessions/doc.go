// Package sessions reads live harness sessions through vulture and gives
// vulture's events as they are, each with what package stream adds: its
// key, its time and its place. It parses no transcript itself.
//
// Which events are given and which are left out is listed in
// docs/reading.md, and nothing else is left out.
package sessions
