package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eggoor/eMuster/internal/agent"
	"github.com/eggoor/eMuster/internal/config"
	"github.com/eggoor/eMuster/internal/limits"
	"github.com/eggoor/eMuster/internal/secret"
)

// checkStatus returns what check printed for id, without the id.
func checkStatus(out, id string) string {
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 1 && f[0] == id {
			return strings.Join(f[1:], " ")
		}
	}
	return ""
}

func TestQuickCheckRemembersDeepCheck(t *testing.T) {
	start := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	now := start
	var result agent.Result
	var runErr error
	d := baseDeps(start)
	d.now = func() time.Time { return now }
	d.runAgent = func(ctx context.Context, p config.Provider, workdir, briefPath, logPath string, secrets secret.Store, env []string) (agent.Result, error) {
		return result, runErr
	}
	withDeps(t, d)

	ok := agent.Result{Outcome: limits.Outcome{Kind: limits.KindOK}}
	login := agent.Result{ExitCode: 1, Outcome: limits.Outcome{Kind: limits.KindLogin, Reason: "not logged in"}}
	crash := agent.Result{ExitCode: 2, Outcome: limits.Outcome{Kind: limits.KindOther}}
	const disabled = "disabled until 2026-12-30T12:00:00Z: login required (--deep tests it again)"

	type deep struct {
		result agent.Result
		err    error
	}
	tests := []struct {
		name  string
		deep  []deep
		later time.Duration
		want  string
	}{
		{"never tested", nil, 0, "set up, not tested (--deep tests it)"},
		{"passed", []deep{{result: ok}}, 5 * time.Minute, "set up, test passed 5m ago"},
		{"crashed", []deep{{result: crash}}, 3 * time.Hour, "set up, test failed 3h ago (--deep tests it again)"},
		{"did not start", []deep{{err: errors.New("no such file")}}, 0, "set up, test failed just now (--deep tests it again)"},
		{"passed, then crashed", []deep{{result: ok}, {result: crash}}, 0, "set up, test failed just now (--deep tests it again)"},
		{"needs login", []deep{{result: login}}, time.Hour, disabled},
		{"disabled time is over", []deep{{result: login}}, 72 * time.Hour, "set up, test failed 3d ago (--deep tests it again)"},
		{"logged in since", []deep{{result: login}, {result: ok}}, time.Minute, "set up, test passed 1m ago"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			now = start
			root := t.TempDir()
			configDir := filepath.Join(root, "config")
			writeProviders(t, configDir, config.File{Schema: 1, Providers: []config.Provider{
				{ID: "ag", Kind: "agent", Capabilities: []string{"code"}, Command: []string{"tool", "{prompt}"}},
			}})
			base := []string{"--config-dir", configDir, "--state-dir", filepath.Join(root, "state")}
			run := func(args ...string) (int, string, string) {
				return runCLI(t, append(append([]string{}, base...), args...)...)
			}
			for _, step := range tc.deep {
				result, runErr = step.result, step.err
				run("check", "--deep", "ag")
			}
			now = start.Add(tc.later)

			code, out, errOut := run("check")
			if got := checkStatus(out, "ag"); code != exitOK || got != tc.want {
				t.Fatalf("exit=%d status=%q want=%q err=%q", code, got, tc.want, errOut)
			}
			_, out, _ = run("list")
			if got, want := strings.Contains(out, "availability=available"), !strings.HasPrefix(tc.want, "disabled"); got != want {
				t.Fatalf("available=%v want=%v: %s", got, want, out)
			}
		})
	}
}

func TestAgentWithoutItsSecret(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	stored := &fakeSecretStore{values: map[string]string{}}
	var ran []string
	d := baseDeps(now)
	d.newSecret = func(map[string]config.SecretSpec, string, func(string) string) secret.Store { return stored }
	d.runAgent = func(ctx context.Context, p config.Provider, workdir, briefPath, logPath string, secrets secret.Store, env []string) (agent.Result, error) {
		ran = append(ran, p.ID)
		return agent.Result{Outcome: limits.Outcome{Kind: limits.KindOK}}, nil
	}
	withDeps(t, d)

	root := t.TempDir()
	configDir := filepath.Join(root, "config")
	source := filepath.Join(root, "source")
	brief := filepath.Join(root, "brief.md")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{brief, filepath.Join(source, "a.txt")} {
		if err := os.WriteFile(path, []byte("text\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeProviders(t, configDir, config.File{Schema: 1, Providers: []config.Provider{
		{ID: "keyed", Kind: "agent", Capabilities: []string{"code"}, Cost: "free", DataPolicy: "no-training", Order: 1,
			Command: []string{"tool", "{prompt}"}, Env: map[string]string{"TOOL_KEY": "secret:toolkey", "MODE": "plain"}},
		{ID: "plain", Kind: "agent", Capabilities: []string{"code"}, Cost: "free", DataPolicy: "no-training", Order: 2,
			Command: []string{"tool", "{prompt}"}},
	}})
	base := []string{"--config-dir", configDir, "--state-dir", filepath.Join(root, "state")}
	run := func(args ...string) (int, string, string) {
		return runCLI(t, append(append([]string{}, base...), args...)...)
	}

	code, out, _ := run("check")
	if code != exitOK || checkStatus(out, "keyed") != "" || !strings.Contains(out, "1 missing-secret provider(s)") {
		t.Fatalf("check: exit=%d out=%q", code, out)
	}
	const missing = `missing-secret secret "toolkey" not set; run: emuster secret set toolkey`
	for _, args := range [][]string{{"check", "keyed"}, {"check", "--deep", "keyed"}} {
		if code, out, _ := run(args...); code != exitError || checkStatus(out, "keyed") != missing {
			t.Fatalf("%v: exit=%d out=%q", args, code, out)
		}
	}
	if len(ran) != 0 {
		t.Fatalf("deep check started %v without its secret", ran)
	}
	if _, out, _ := run("list"); !strings.Contains(out, "availability=missing secret toolkey") {
		t.Fatalf("list: %q", out)
	}
	_, out, _ = run("--json", "secret", "missing")
	var items []missingSecretItem
	if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 1 || items[0].ID != "keyed" || items[0].Secret != "toolkey" {
		t.Fatalf("secret missing: %v %q", err, out)
	}

	// --auto passes the agent over instead of failing on it.
	code, out, errOut := run("--json", "run", "--auto", "--kind", "agent", "--repo", source, "--brief", brief)
	if got := decodeRun(t, out); code != exitOK || got.Provider != "plain" {
		t.Fatalf("run: exit=%d out=%s err=%s", code, out, errOut)
	}

	// With the secret stored it is an ordinary provider.
	stored.values["toolkey"] = "dummy"
	if code, out, _ := run("check", "--deep", "keyed"); code != exitOK || checkStatus(out, "keyed") != "ready to serve" {
		t.Fatalf("stored: exit=%d out=%q", code, out)
	}
}
