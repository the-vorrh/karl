package recall

import "syscall"

// memoryShort is how short of memory the machine says it is: one when it is
// not, two when it is pressed and four when it is critical.
func memoryShort() int {
	// The level is a number, whose first byte says all of it.
	level, err := syscall.Sysctl("kern.memorystatus_vm_pressure_level")
	if err != nil || level == "" {
		return 1
	}
	return int(level[0])
}
