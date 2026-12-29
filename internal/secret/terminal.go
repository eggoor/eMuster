package secret

import "os"

// IsTerminal reports whether f is a terminal, so that someone can answer there.
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	return isTerminal(f)
}
