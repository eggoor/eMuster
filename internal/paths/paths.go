package paths

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Dirs holds the resolved host config, user config, and state directories.
type Dirs struct {
	HostConfig string
	UserConfig string
	State      string
}

// The program was called muster before it became eMuster. New installations use
// dirName and envPrefix; the old names are still read, so that existing settings,
// jobs and variables keep working.
const (
	dirName         = "emuster"
	legacyDirName   = "muster"
	envPrefix       = "EMUSTER_"
	legacyEnvPrefix = "MUSTER_"
)

// Getenv returns the variable EMUSTER_<name> or, if that is empty, MUSTER_<name>.
func Getenv(env func(string) string, name string) string {
	if v := env(envPrefix + name); v != "" {
		return v
	}
	return env(legacyEnvPrefix + name)
}

// Exists reports whether path exists.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// choose returns the default directory that dir builds from the program's name.
// It uses the old name when only that directory exists. If exists is nil, it
// never considers the old name.
func choose(exists func(string) bool, dir func(name string) string) string {
	current := dir(dirName)
	if exists == nil || exists(current) {
		return current
	}
	if legacy := dir(legacyDirName); exists(legacy) {
		return legacy
	}
	return current
}

// DefaultHostConfig returns the host config directory used when no variable
// sets one. programData is the ProgramData folder and matters on Windows only.
func DefaultHostConfig(goos, programData string, exists func(string) bool) string {
	return choose(exists, func(name string) string {
		if goos == "windows" {
			return joinWindows(programData, name)
		}
		return "/etc/" + name
	})
}

// Resolve returns directories for the given OS and environment.
// env must return the value of an environment variable (empty if unset).
// home is the user's home directory. exists reports whether a path exists; it
// decides whether a directory with the program's old name is used.
func Resolve(env func(string) string, goos, home string, exists func(string) bool) (Dirs, error) {
	if env == nil {
		return Dirs{}, errors.New("env function is nil")
	}
	switch goos {
	case "windows":
		return resolveWindows(env, exists)
	default:
		// Unix-like, including darwin, linux, freebsd, etc.
		return resolveUnix(env, home, exists)
	}
}

func resolveUnix(env func(string) string, home string, exists func(string) bool) (Dirs, error) {
	host := Getenv(env, "HOST_CONFIG_DIR")
	if host == "" {
		host = DefaultHostConfig("linux", "", exists)
	}

	user := Getenv(env, "CONFIG_DIR")
	if user == "" {
		if xdg := env("XDG_CONFIG_HOME"); xdg != "" {
			user = choose(exists, func(name string) string { return joinUnix(xdg, name) })
		} else {
			if home == "" {
				return Dirs{}, fmt.Errorf("cannot resolve user config dir: home is empty and XDG_CONFIG_HOME/EMUSTER_CONFIG_DIR not set")
			}
			user = choose(exists, func(name string) string { return joinUnix(home, ".config", name) })
		}
	}

	state := Getenv(env, "STATE_DIR")
	if state == "" {
		if xdg := env("XDG_STATE_HOME"); xdg != "" {
			state = choose(exists, func(name string) string { return joinUnix(xdg, name) })
		} else {
			if home == "" {
				return Dirs{}, fmt.Errorf("cannot resolve state dir: home is empty and XDG_STATE_HOME/EMUSTER_STATE_DIR not set")
			}
			state = choose(exists, func(name string) string { return joinUnix(home, ".local", "state", name) })
		}
	}

	return Dirs{HostConfig: host, UserConfig: user, State: state}, nil
}

func resolveWindows(env func(string) string, exists func(string) bool) (Dirs, error) {
	host := Getenv(env, "HOST_CONFIG_DIR")
	if host == "" {
		pd := env("ProgramData")
		if pd == "" {
			return Dirs{}, fmt.Errorf("cannot resolve host config dir: ProgramData is empty and EMUSTER_HOST_CONFIG_DIR not set")
		}
		host = DefaultHostConfig("windows", pd, exists)
	}

	user := Getenv(env, "CONFIG_DIR")
	if user == "" {
		appData := env("APPDATA")
		if appData == "" {
			return Dirs{}, fmt.Errorf("cannot resolve user config dir: APPDATA is empty and EMUSTER_CONFIG_DIR not set")
		}
		user = choose(exists, func(name string) string { return joinWindows(appData, name) })
	}

	state := Getenv(env, "STATE_DIR")
	if state == "" {
		local := env("LOCALAPPDATA")
		if local == "" {
			return Dirs{}, fmt.Errorf("cannot resolve state dir: LOCALAPPDATA is empty and EMUSTER_STATE_DIR not set")
		}
		state = choose(exists, func(name string) string { return joinWindows(local, name, "state") })
	}

	return Dirs{HostConfig: host, UserConfig: user, State: state}, nil
}

func joinUnix(elem ...string) string {
	// Use forward slashes regardless of host.
	cleaned := make([]string, 0, len(elem))
	for i, e := range elem {
		if i > 0 {
			e = strings.TrimPrefix(e, "/")
		}
		e = strings.TrimSuffix(e, "/")
		if e != "" {
			cleaned = append(cleaned, e)
		}
	}
	if len(cleaned) == 0 {
		return ""
	}
	return strings.Join(cleaned, "/")
}

func joinWindows(elem ...string) string {
	// Use backslashes regardless of host.
	cleaned := make([]string, 0, len(elem))
	for i, e := range elem {
		e = strings.ReplaceAll(e, "/", "\\")
		if i > 0 {
			e = strings.TrimPrefix(e, "\\")
		}
		e = strings.TrimSuffix(e, "\\")
		if e != "" {
			cleaned = append(cleaned, e)
		}
	}
	if len(cleaned) == 0 {
		return ""
	}
	return strings.Join(cleaned, "\\")
}

// Default resolves directories using the real environment.
func Default() (Dirs, error) {
	home, _ := os.UserHomeDir()
	return Resolve(os.Getenv, runtime.GOOS, home, Exists)
}

// Join joins path elements using the OS-appropriate separator for the given goos.
// This is mainly useful for callers that need to construct paths under a resolved dir.
func Join(goos string, elem ...string) string {
	if goos == "windows" {
		return joinWindows(elem...)
	}
	// For actual host operations prefer filepath.Join; this uses forward slashes
	// for consistency in Unix-like test expectations.
	if runtime.GOOS == "windows" && goos != "windows" {
		return joinUnix(elem...)
	}
	return filepath.Join(elem...)
}
