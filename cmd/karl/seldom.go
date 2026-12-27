package main

import "runtime/debug"

// lessOften is how much garbage may gather, in hundredths of what is kept,
// before it is collected. Go's own is 100.
const lessOften = 400

// seldom has garbage collected less often, and returns what puts it back.
//
// The collector works on threads of its own, which a share's rests can't
// count. A backup leaves much small garbage and keeps little, so at Go's own
// pace that was a sixth of its work, and it used 0.30 of a core when told
// 0.25. Whoever set GOGC higher, or off, keeps what they set.
func seldom() func() {
	was := debug.SetGCPercent(lessOften)
	if was < 0 || was > lessOften {
		debug.SetGCPercent(was)
	}
	return func() { debug.SetGCPercent(was) }
}
