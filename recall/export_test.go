// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"

// Dressing gives made events text of real size, for tests outside the
// package that measure memory.
func Dressing(seed uint64) func(*vulturev1.Event) {
	return newTexture(seed).dress
}

// CommonWord is the word the made text says most.
func CommonWord(seed uint64) string { return newTexture(seed).common[0] }
