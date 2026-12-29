package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eggoor/eMuster/internal/paths"
)

// TestMain points eMuster's host, user and state directories at a temporary
// directory, so that a test which forgets --config-dir or --state-dir can
// never read or change the real configuration, secrets setup or jobs. A test
// that forgets withDeps gets baseDeps without any program on PATH, so that it
// cannot start an agent CLI of the machine it runs on.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "emuster-cli-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for name, sub := range map[string]string{
		"EMUSTER_HOST_CONFIG_DIR": "host",
		"EMUSTER_CONFIG_DIR":      "config",
		"EMUSTER_STATE_DIR":       "state",
	} {
		if err := os.Setenv(name, filepath.Join(dir, sub)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	cliDeps = baseDeps(time.Now())
	cliDeps.lookPath = func(string) (string, error) { return "", os.ErrNotExist }
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func TestDefaultDirsAreIsolated(t *testing.T) {
	dirs, err := paths.Default()
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Clean(os.TempDir()) + string(filepath.Separator)
	for _, d := range []string{dirs.HostConfig, dirs.UserConfig, dirs.State} {
		if !strings.HasPrefix(d, tmp) {
			t.Fatalf("directory %s is outside the temporary directory %s", d, tmp)
		}
	}
}
