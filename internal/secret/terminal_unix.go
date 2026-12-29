//go:build !windows

package secret

import (
	"os"
	"os/exec"
)

// isTerminal reports whether f is a character device other than /dev/null,
// which programs started without an input get as stdin.
func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(fi, null)
}

func disableEcho(f *os.File) (func() error, error) {
	// Use stty as specified. Connect to the provided terminal.
	if err := runStty(f, "-echo"); err != nil {
		return func() error { return nil }, err
	}
	return func() error {
		return runStty(f, "echo")
	}, nil
}

func runStty(f *os.File, arg string) error {
	cmd := exec.Command("stty", arg)
	cmd.Stdin = f
	// stty may write to stderr on some systems; don't capture secret-related output.
	// But we don't want to pollute stdout either.
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Run()
}
