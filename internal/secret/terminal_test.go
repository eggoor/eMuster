package secret

import (
	"os"
	"path/filepath"
	"testing"
)

// Programs started without an input get the null device or a pipe as stdin, and
// nobody can answer a question there.
func TestIsTerminalWithoutOne(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	file, err := os.Create(filepath.Join(t.TempDir(), "in"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for name, f := range map[string]*os.File{"nil": nil, "null device": null, "pipe": r, "file": file} {
		if IsTerminal(f) {
			t.Errorf("%s counts as a terminal", name)
		}
	}
}
