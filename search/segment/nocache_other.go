//go:build !darwin

package segment

import "os"

// uncached does nothing where the system has no way to ask.
func uncached(*os.File) {}
