package paths

import (
	"slices"
	"strings"
	"testing"
)

func TestResolve(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		goos    string
		home    string
		exists  []string
		want    Dirs
		wantErr string
	}{
		{
			name: "linux defaults",
			goos: "linux",
			home: "/home/alice",
			want: Dirs{
				HostConfig: "/etc/emuster",
				UserConfig: "/home/alice/.config/emuster",
				State:      "/home/alice/.local/state/emuster",
			},
		},
		{
			name: "darwin defaults",
			goos: "darwin",
			home: "/Users/alice",
			want: Dirs{
				HostConfig: "/etc/emuster",
				UserConfig: "/Users/alice/.config/emuster",
				State:      "/Users/alice/.local/state/emuster",
			},
		},
		{
			name: "linux xdg overrides",
			goos: "linux",
			home: "/home/alice",
			env: map[string]string{
				"XDG_CONFIG_HOME": "/xdg/config",
				"XDG_STATE_HOME":  "/xdg/state",
			},
			want: Dirs{
				HostConfig: "/etc/emuster",
				UserConfig: "/xdg/config/emuster",
				State:      "/xdg/state/emuster",
			},
		},
		{
			name: "linux variable overrides",
			goos: "linux",
			home: "/home/alice",
			env: map[string]string{
				"EMUSTER_HOST_CONFIG_DIR": "/h",
				"EMUSTER_CONFIG_DIR":      "/u",
				"EMUSTER_STATE_DIR":       "/s",
				"XDG_CONFIG_HOME":         "/xdg/config",
				"XDG_STATE_HOME":          "/xdg/state",
			},
			want: Dirs{
				HostConfig: "/h",
				UserConfig: "/u",
				State:      "/s",
			},
		},
		{
			name: "windows defaults",
			goos: "windows",
			home: `C:\Users\alice`,
			env: map[string]string{
				"ProgramData":  `C:\ProgramData`,
				"APPDATA":      `C:\Users\alice\AppData\Roaming`,
				"LOCALAPPDATA": `C:\Users\alice\AppData\Local`,
			},
			want: Dirs{
				HostConfig: `C:\ProgramData\emuster`,
				UserConfig: `C:\Users\alice\AppData\Roaming\emuster`,
				State:      `C:\Users\alice\AppData\Local\emuster\state`,
			},
		},
		{
			name: "windows overrides",
			goos: "windows",
			home: `C:\Users\alice`,
			env: map[string]string{
				"EMUSTER_HOST_CONFIG_DIR": `D:\host`,
				"EMUSTER_CONFIG_DIR":      `D:\user`,
				"EMUSTER_STATE_DIR":       `D:\state`,
			},
			want: Dirs{
				HostConfig: `D:\host`,
				UserConfig: `D:\user`,
				State:      `D:\state`,
			},
		},
		{
			name: "windows missing ProgramData",
			goos: "windows",
			env: map[string]string{
				"APPDATA":      `C:\Users\alice\AppData\Roaming`,
				"LOCALAPPDATA": `C:\Users\alice\AppData\Local`,
			},
			wantErr: "ProgramData",
		},
		{
			name: "windows missing APPDATA",
			goos: "windows",
			env: map[string]string{
				"ProgramData":  `C:\ProgramData`,
				"LOCALAPPDATA": `C:\Users\alice\AppData\Local`,
			},
			wantErr: "APPDATA",
		},
		{
			name: "windows missing LOCALAPPDATA",
			goos: "windows",
			env: map[string]string{
				"ProgramData": `C:\ProgramData`,
				"APPDATA":     `C:\Users\alice\AppData\Roaming`,
			},
			wantErr: "LOCALAPPDATA",
		},
		{
			name: "windows host override avoids ProgramData requirement",
			goos: "windows",
			env: map[string]string{
				"EMUSTER_HOST_CONFIG_DIR": `D:\host`,
				"APPDATA":                 `C:\Users\alice\AppData\Roaming`,
				"LOCALAPPDATA":            `C:\Users\alice\AppData\Local`,
			},
			want: Dirs{
				HostConfig: `D:\host`,
				UserConfig: `C:\Users\alice\AppData\Roaming\emuster`,
				State:      `C:\Users\alice\AppData\Local\emuster\state`,
			},
		},
		{
			name:    "unix missing home without overrides",
			goos:    "linux",
			home:    "",
			wantErr: "home is empty",
		},
		{
			name: "unix missing home but overrides set",
			goos: "linux",
			home: "",
			env: map[string]string{
				"EMUSTER_CONFIG_DIR": "/u",
				"EMUSTER_STATE_DIR":  "/s",
			},
			want: Dirs{
				HostConfig: "/etc/emuster",
				UserConfig: "/u",
				State:      "/s",
			},
		},
		{
			name: "freebsd defaults",
			goos: "freebsd",
			home: "/home/alice",
			want: Dirs{
				HostConfig: "/etc/emuster",
				UserConfig: "/home/alice/.config/emuster",
				State:      "/home/alice/.local/state/emuster",
			},
		},
		{
			name: "linux old directories still used",
			goos: "linux",
			home: "/home/alice",
			exists: []string{
				"/etc/muster",
				"/home/alice/.config/muster",
				"/home/alice/.local/state/muster",
			},
			want: Dirs{
				HostConfig: "/etc/muster",
				UserConfig: "/home/alice/.config/muster",
				State:      "/home/alice/.local/state/muster",
			},
		},
		{
			name: "linux old xdg directories still used",
			goos: "linux",
			home: "/home/alice",
			env: map[string]string{
				"XDG_CONFIG_HOME": "/xdg/config",
				"XDG_STATE_HOME":  "/xdg/state",
			},
			exists: []string{"/xdg/config/muster", "/xdg/state/muster"},
			want: Dirs{
				HostConfig: "/etc/emuster",
				UserConfig: "/xdg/config/muster",
				State:      "/xdg/state/muster",
			},
		},
		{
			name: "windows old directories still used",
			goos: "windows",
			env: map[string]string{
				"ProgramData":  `C:\ProgramData`,
				"APPDATA":      `C:\Users\alice\AppData\Roaming`,
				"LOCALAPPDATA": `C:\Users\alice\AppData\Local`,
			},
			exists: []string{
				`C:\ProgramData\muster`,
				`C:\Users\alice\AppData\Roaming\muster`,
				`C:\Users\alice\AppData\Local\muster\state`,
			},
			want: Dirs{
				HostConfig: `C:\ProgramData\muster`,
				UserConfig: `C:\Users\alice\AppData\Roaming\muster`,
				State:      `C:\Users\alice\AppData\Local\muster\state`,
			},
		},
		{
			name: "current directories win over old ones, each on its own",
			goos: "linux",
			home: "/home/alice",
			exists: []string{
				"/etc/muster",
				"/etc/emuster",
				"/home/alice/.config/muster",
				"/home/alice/.config/emuster",
				"/home/alice/.local/state/muster",
			},
			want: Dirs{
				HostConfig: "/etc/emuster",
				UserConfig: "/home/alice/.config/emuster",
				State:      "/home/alice/.local/state/muster",
			},
		},
		{
			name: "old variables still work",
			goos: "linux",
			home: "/home/alice",
			env: map[string]string{
				"MUSTER_HOST_CONFIG_DIR": "/h",
				"MUSTER_CONFIG_DIR":      "/u",
				"MUSTER_STATE_DIR":       "/s",
			},
			want: Dirs{HostConfig: "/h", UserConfig: "/u", State: "/s"},
		},
		{
			name: "current variables win over old ones",
			goos: "linux",
			home: "/home/alice",
			env: map[string]string{
				"EMUSTER_CONFIG_DIR": "/new",
				"MUSTER_CONFIG_DIR":  "/old",
				"MUSTER_STATE_DIR":   "/s",
			},
			want: Dirs{HostConfig: "/etc/emuster", UserConfig: "/new", State: "/s"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := tt.env
			if env == nil {
				env = map[string]string{}
			}
			exists := func(path string) bool { return slices.Contains(tt.exists, path) }
			got, err := Resolve(func(k string) string { return env[k] }, tt.goos, tt.home, exists)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error %q does not contain %q", err.Error(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestResolveNilEnv(t *testing.T) {
	_, err := Resolve(nil, "linux", "/home/a", nil)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestDefault(t *testing.T) {
	// Just ensure it doesn't panic and returns something sensible.
	d, err := Default()
	if err != nil {
		t.Fatalf("Default: %v", err)
	}
	if d.HostConfig == "" || d.UserConfig == "" || d.State == "" {
		t.Fatalf("Default returned empty dirs: %+v", d)
	}
}
