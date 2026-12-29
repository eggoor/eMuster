package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eggoor/eMuster/internal/agent"
	"github.com/eggoor/eMuster/internal/config"
	"github.com/eggoor/eMuster/internal/limits"
	"github.com/eggoor/eMuster/internal/secret"
	"github.com/eggoor/eMuster/internal/state"
)

// deepFixture has a provider of each sort: agents that work, need a login, are
// not installed or lack their key, and APIs with a key, without one and with
// none needed. tested collects the agents and API paths that were really used.
type deepFixture struct {
	configDir, stateDir string

	mu     sync.Mutex
	tested []string
}

func (f *deepFixture) add(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tested = append(f.tested, s)
}

// take returns what was tested since the last call, sorted.
func (f *deepFixture) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	got := f.tested
	f.tested = nil
	slices.Sort(got)
	return got
}

func (f *deepFixture) run(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	return runCLI(t, append([]string{"--config-dir", f.configDir, "--state-dir", f.stateDir}, args...)...)
}

func newDeepFixture(t *testing.T) *deepFixture {
	t.Helper()
	root := t.TempDir()
	f := &deepFixture{configDir: filepath.Join(root, "config"), stateDir: filepath.Join(root, "state")}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"data":[{"id":"m"}]}`)
			return
		}
		f.add(strings.Split(r.URL.Path, "/")[1])
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"OK\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)

	d := baseDeps(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	d.httpClient = srv.Client()
	d.lookPath = func(name string) (string, error) {
		if name == "tool" {
			return "/opt/bin/tool", nil
		}
		return "", os.ErrNotExist
	}
	d.newSecret = func(map[string]config.SecretSpec, string, func(string) string) secret.Store {
		return &fakeSecretStore{values: map[string]string{"stored": "dummy"}}
	}
	d.runAgent = func(ctx context.Context, p config.Provider, workdir, briefPath, logPath string, secrets secret.Store, env []string) (agent.Result, error) {
		f.add(p.ID)
		if p.ID == "ag-login" {
			return agent.Result{ExitCode: 1, Outcome: limits.Outcome{Kind: limits.KindLogin, Reason: "not logged in"}}, nil
		}
		return agent.Result{Outcome: limits.Outcome{Kind: limits.KindOK}}, nil
	}
	withDeps(t, d)

	ag := func(id, program string, env map[string]string) config.Provider {
		return config.Provider{ID: id, Kind: "agent", Capabilities: []string{"code"}, Command: []string{program, "{prompt}"}, Env: env}
	}
	ap := func(id, secretName string) config.Provider {
		return config.Provider{ID: id, Kind: "api", Capabilities: []string{"text"},
			API: &config.APISpec{BaseURL: srv.URL + "/" + id, Model: "m", Secret: secretName}}
	}
	writeProviders(t, f.configDir, config.File{Schema: 1, Providers: []config.Provider{
		ag("ag-ok", "tool", nil),
		ag("ag-login", "tool", nil),
		ag("ag-gone", "gone", nil),
		ag("ag-nokey", "tool", map[string]string{"KEY": "secret:absent"}),
		ag("ag-key", "tool", map[string]string{"KEY": "secret:stored"}),
		ap("ap-key", "stored"),
		ap("ap-nokey", "absent"),
		ap("ap-free", ""),
	}})
	return f
}

var deepTested = []string{"ag-key", "ag-login", "ag-ok", "ap-free", "ap-key"}

func TestDeepCheckWithoutIDsTestsAllSetUp(t *testing.T) {
	f := newDeepFixture(t)
	code, out, errOut := f.run(t, "check", "--deep")
	if got := f.take(); !slices.Equal(got, deepTested) {
		t.Fatalf("tested %v, want %v", got, deepTested)
	}
	if code != exitError { // ag-login and ag-gone fail
		t.Fatalf("exit=%d", code)
	}
	for id, want := range map[string]string{
		"ag-ok":    "ready to serve",
		"ag-key":   "ready to serve",
		"ap-key":   "ready to serve",
		"ap-free":  "ready to serve",
		"ag-login": "login not logged in; log in, then run: emuster check --deep ag-login",
		"ag-gone":  "missing gone not found on PATH",
		"ag-nokey": "",
		"ap-nokey": "",
	} {
		if got := checkStatus(out, id); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
	if !strings.Contains(out, "2 missing-secret provider(s)") || !strings.Contains(errOut, testingNote) {
		t.Fatalf("out=%q err=%q", out, errOut)
	}

	// Without --deep nothing is started, and nothing announced.
	if _, _, errOut := f.run(t, "check"); len(f.take()) != 0 || strings.Contains(errOut, testingNote) {
		t.Fatalf("quick check tested providers: err=%q", errOut)
	}
}

// A deep check can fail before the chat, while the models are listed. That must
// replace an earlier "passed"; a check that could not test anything must not.
func TestDeepCheckFailingBeforeTheChat(t *testing.T) {
	modelsStatus, stored := http.StatusOK, true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.WriteHeader(modelsStatus)
			io.WriteString(w, `{"data":[{"id":"m"}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"OK\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	d := baseDeps(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	d.newSecret = func(map[string]config.SecretSpec, string, func(string) string) secret.Store {
		values := map[string]string{}
		if stored {
			values["key"] = "dummy"
		}
		return &fakeSecretStore{values: values}
	}
	withDeps(t, d)
	root := t.TempDir()
	f := &deepFixture{configDir: filepath.Join(root, "config"), stateDir: filepath.Join(root, "state")}
	writeProviders(t, f.configDir, config.File{Schema: 1, Providers: []config.Provider{
		{ID: "ap", Kind: "api", Capabilities: []string{"text"}, API: &config.APISpec{BaseURL: srv.URL, Model: "m", Secret: "key"}},
	}})
	const passed, failed = "set up, test passed just now", "set up, test failed just now (--deep tests it again)"
	for _, step := range []struct {
		name         string
		modelsStatus int
		stored       bool
		wantCode     int
		later        string // what a quick check says once all is well again
	}{
		{"works", http.StatusOK, true, exitOK, passed},
		{"key gone", http.StatusOK, false, exitError, passed},
		{"models fail", http.StatusInternalServerError, true, exitError, failed},
		{"key gone after a failure", http.StatusOK, false, exitError, failed},
		{"works again", http.StatusOK, true, exitOK, passed},
	} {
		modelsStatus, stored = step.modelsStatus, step.stored
		if code, out, _ := f.run(t, "check", "--deep", "ap"); code != step.wantCode {
			t.Fatalf("%s: exit=%d out=%q", step.name, code, out)
		}
		modelsStatus, stored = http.StatusOK, true
		if _, out, _ := f.run(t, "check"); checkStatus(out, "ap") != step.later {
			t.Fatalf("%s: later %q, want %q", step.name, checkStatus(out, "ap"), step.later)
		}
	}
}

func TestCheckProvidersSeveralAtATimeInOrder(t *testing.T) {
	var mu sync.Mutex
	running, most := 0, 0
	full := make(chan struct{}) // closed once checkParallel agents run at the same time
	d := baseDeps(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	d.runAgent = func(ctx context.Context, p config.Provider, workdir, briefPath, logPath string, secrets secret.Store, env []string) (agent.Result, error) {
		mu.Lock()
		running++
		if most = max(most, running); most == checkParallel {
			select {
			case <-full:
			default:
				close(full)
			}
		}
		mu.Unlock()
		defer func() { mu.Lock(); running--; mu.Unlock() }()
		select {
		case <-full:
			return agent.Result{Outcome: limits.Outcome{Kind: limits.KindOK}}, nil
		case <-time.After(10 * time.Second):
			return agent.Result{}, errors.New("not run in parallel")
		}
	}
	store, err := state.Open(t.TempDir(), d.now)
	if err != nil {
		t.Fatal(err)
	}
	var providers []config.Provider
	for i := range 3 * checkParallel {
		providers = append(providers, config.Provider{ID: fmt.Sprintf("p%02d", i), Kind: "agent", Command: []string{"tool", "{prompt}"}})
	}
	items := checkProviders(context.Background(), d, &fakeSecretStore{}, store, providers, true, d.now())
	for i, item := range items {
		// LastTest comes from the state file, so no update got lost either.
		if item.ID != providers[i].ID || item.Result != "ok" || item.LastTest != state.TestPassed {
			t.Fatalf("item %d = %+v", i, item)
		}
	}
	if most != checkParallel {
		t.Fatalf("%d checks at the same time, want %d", most, checkParallel)
	}
}

func TestDeepCheckOfHangingAgent(t *testing.T) {
	f := newDeepFixture(t)
	var limit time.Duration
	d := cliDeps
	d.runAgent = func(ctx context.Context, p config.Provider, workdir, briefPath, logPath string, secrets secret.Store, env []string) (agent.Result, error) {
		if deadline, ok := ctx.Deadline(); ok {
			limit = time.Until(deadline)
		}
		return agent.Result{ExitCode: -1, TimedOut: true, Duration: checkTimeout, Outcome: limits.Outcome{Kind: limits.KindOther}}, nil
	}
	withDeps(t, d)
	code, out, _ := f.run(t, "check", "--deep", "ag-ok")
	if code != exitError || checkStatus(out, "ag-ok") != "error test job stopped: not finished after 3m0s" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
	if limit <= 0 || limit > checkTimeout {
		t.Fatalf("the agent got %v, want at most %v", limit, checkTimeout)
	}
}

func TestSetupEndsWithDeepCheck(t *testing.T) {
	setupArgs := []string{"setup", "--none", "--skip-config"}
	t.Run("tests what is set up", func(t *testing.T) {
		f := newDeepFixture(t)
		// A provider disabled earlier is tested too, and enabled when it passes.
		store, err := state.Open(f.stateDir, cliDeps.now)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Update(func(s *state.File) error {
			s.Disable("ag-ok", cliDeps.now().Add(time.Hour), "login required")
			return nil
		}); err != nil {
			t.Fatal(err)
		}

		code, out, errOut := f.run(t, setupArgs...)
		if code != exitOK {
			t.Fatalf("a failed test must not fail setup: exit=%d err=%q", code, errOut)
		}
		if got := f.take(); !slices.Equal(got, deepTested) {
			t.Fatalf("tested %v, want %v", got, deepTested)
		}
		_, tail, found := strings.Cut(out, testingNote+"\n")
		if !found {
			t.Fatalf("no note: %q", out)
		}
		var ids []string
		for _, line := range strings.Split(strings.TrimSpace(tail), "\n") {
			ids = append(ids, strings.Fields(line)[0])
		}
		if want := []string{"ag-ok", "ag-login", "ag-key", "ap-key", "ap-free"}; !slices.Equal(ids, want) {
			t.Fatalf("setup ends with %v, want %v", ids, want)
		}
		if got := checkStatus(tail, "ag-ok"); got != "ready to serve" {
			t.Fatalf("ag-ok: %q", got)
		}
		if ps := disabledTill(t, f.stateDir, "ag-ok", cliDeps.now()); ps.DisabledTill != nil {
			t.Fatalf("ag-ok still disabled: %+v", ps)
		}
	})
	t.Run("json", func(t *testing.T) {
		f := newDeepFixture(t)
		_, out, errOut := f.run(t, append([]string{"--json"}, setupArgs...)...)
		var res struct {
			Checks []checkItem `json:"checks"`
		}
		if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.Checks) != len(deepTested) {
			t.Fatalf("%v: %s", err, out)
		}
		if !strings.Contains(errOut, testingNote) {
			t.Fatalf("err=%q", errOut)
		}
	})
	for _, flag := range []string{"--no-check", "--dry-run"} {
		t.Run(flag, func(t *testing.T) {
			f := newDeepFixture(t)
			code, out, _ := f.run(t, append(slices.Clone(setupArgs), flag)...)
			if got := f.take(); code != exitOK || len(got) != 0 || strings.Contains(out, testingNote) {
				t.Fatalf("exit=%d tested=%v out=%q", code, got, out)
			}
		})
	}
	t.Run("nothing set up", func(t *testing.T) {
		f := newDeepFixture(t)
		writeProviders(t, f.configDir, config.File{Schema: 1, Providers: []config.Provider{
			{ID: "ag-gone", Kind: "agent", Capabilities: []string{"code"}, Command: []string{"gone", "{prompt}"}},
		}})
		if code, out, _ := f.run(t, setupArgs...); code != exitOK || !strings.Contains(out, "No provider to test yet") {
			t.Fatalf("exit=%d out=%q", code, out)
		}
	})
}

func TestNoConfigOffersSetup(t *testing.T) {
	const question = `Run "emuster setup" now? [y/N]`
	const hint = `Run "emuster setup" to create one.`
	brief := filepath.Join(t.TempDir(), "brief.md")
	if err := os.WriteFile(brief, []byte("question\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	commands := []struct {
		args       []string
		withoutCfg int // exit code when there is still no config
	}{
		{nil, exitUsage},
		{[]string{"list"}, exitOK},
		{[]string{"check"}, exitOK},
		{[]string{"check", "--deep"}, exitOK},
		{[]string{"run", "--auto", "--kind", "api", "--brief", brief}, exitNoProvider},
		{[]string{"secret", "missing"}, exitOK},
	}
	for _, c := range commands {
		for _, tc := range []struct {
			name       string
			terminal   bool
			json       bool
			hostConfig bool
			input      string
			wantAsk    bool
			wantHint   bool
			wantSetup  bool
		}{
			{name: "yes", terminal: true, input: "y\n", wantAsk: true, wantSetup: true},
			{name: "no", terminal: true, input: "n\n", wantAsk: true},
			{name: "no answer", terminal: true, wantAsk: true},
			{name: "not a terminal", input: "y\n", wantHint: true},
			{name: "json", terminal: true, json: true, input: "y\n", wantHint: true},
			{name: "host config", terminal: true, hostConfig: true, input: "y\n"},
		} {
			t.Run(strings.Join(c.args[:min(2, len(c.args))], " ")+"/"+tc.name, func(t *testing.T) {
				root := t.TempDir()
				host, user := filepath.Join(root, "host"), filepath.Join(root, "user")
				t.Setenv("EMUSTER_HOST_CONFIG_DIR", host)
				var mu sync.Mutex
				tests := map[string]int{}
				d := baseDeps(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
				d.isTerminal = func(io.Reader) bool { return tc.terminal }
				d.lookPath = func(name string) (string, error) {
					if name == "codex" {
						return "/opt/bin/codex", nil
					}
					return "", os.ErrNotExist
				}
				d.runAgent = func(ctx context.Context, p config.Provider, workdir, briefPath, logPath string, secrets secret.Store, env []string) (agent.Result, error) {
					mu.Lock()
					defer mu.Unlock()
					tests[p.ID]++
					return agent.Result{Outcome: limits.Outcome{Kind: limits.KindOK}}, nil
				}
				withDeps(t, d)
				if tc.hostConfig {
					writeProviders(t, host, config.File{Schema: 1})
				}
				args := []string{"--config-dir", user, "--state-dir", filepath.Join(root, "state")}
				if tc.json {
					args = append(args, "--json")
				}
				code, out, errOut := runCLIWithInput(t, tc.input, append(args, c.args...)...)

				if got := strings.Contains(errOut, question); got != tc.wantAsk {
					t.Fatalf("asked=%v: %q", got, errOut)
				}
				if got := strings.Contains(errOut, hint); got != tc.wantHint {
					t.Fatalf("hint=%v: %q", got, errOut)
				}
				// stdout belongs to the command and may be a file; setup's
				// report and its questions must not end up there.
				if strings.Contains(out, "providers.json in") || strings.Contains(out, "Detected CLIs") {
					t.Fatalf("offer or setup on stdout: %q", out)
				}
				if got := strings.Contains(errOut, "Detected CLIs"); got != tc.wantSetup {
					t.Fatalf("setup report on stderr=%v: %q", got, errOut)
				}
				_, err := os.Stat(filepath.Join(user, "providers.json"))
				if got := err == nil; got != tc.wantSetup {
					t.Fatalf("config written=%v", got)
				}
				if !tc.wantSetup {
					if code != c.withoutCfg || len(tests) != 0 {
						t.Fatalf("exit=%d want=%d tested=%v", code, c.withoutCfg, tests)
					}
					return
				}
				// Setup tested the one installed agent, or check --deep did: not both.
				if len(tests) != 1 || tests["codex"] != 1 {
					t.Fatalf("tested %v", tests)
				}
				if len(c.args) > 0 && c.args[0] == "list" && !strings.Contains(out, "openrouter") {
					t.Fatalf("list did not go on after setup: %q", out)
				}
			})
		}
	}
}
