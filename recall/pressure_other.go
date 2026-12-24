//go:build !darwin

package recall

// memoryShort says the machine is not short where it cannot be asked.
func memoryShort() int { return 1 }
