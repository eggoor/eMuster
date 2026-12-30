package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eggoor/eMuster/internal/agent"
	"github.com/eggoor/eMuster/internal/config"
	"github.com/eggoor/eMuster/internal/limits"
	"github.com/eggoor/eMuster/internal/paths"
	"github.com/eggoor/eMuster/internal/secret"
	"github.com/eggoor/eMuster/internal/state"
)

// job writes a job into the state directory of the bench and returns its id.
func (b *workerBench) job(t *testing.T, meta jobMeta) string {
	t.Helper()
	dir := ensureJobDir(b.state, meta.ID)
	if err := os.MkdirAll(jobWorkspaceDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if meta.CreatedAt == "" {
		meta.CreatedAt = b.now.Add(-time.Minute).Format(time.RFC3339)
	}
	if err := saveJobMeta(dir, meta); err != nil {
		t.Fatal(err)
	}
	return meta.ID
}

func (b *workerBench) meta(t *testing.T, id string) jobMeta {
	t.Helper()
	meta, err := loadJobMeta(ensureJobDir(b.state, id))
	if err != nil {
		t.Fatal(err)
	}
	return meta
}

func runResult(t *testing.T, out string) runJSONResult {
	t.Helper()
	var r runJSONResult
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return r
}

func cliProvider(id string, order int) config.Provider {
	return config.Provider{ID: id, Kind: "agent", Capabilities: []string{"code"}, Order: order, Cost: "free", DataPolicy: "no-training",
		Command: []string{"fake", "{prompt}"}, Requires: []string{"fake"}}
}

func foundPath(name string) (string, error) { return name, nil }

func TestRunInsideJob(t *testing.T) {
	m := newFakeModel(t, answer("fine", "stop"))
	paid, trains := m.provider("paid", 2, "text"), m.provider("trains", 3, "text")
	paid.Cost, trains.DataPolicy = "paid", "trains"
	tests := []struct {
		name         string
		parent       jobMeta
		args         []string
		wantProvider string // empty: no provider
		wantPaid     bool   // permissions stored with the new job
		wantTraining bool
	}{
		{"agents are left out", jobMeta{AllowPaid: true, AllowTraining: true}, []string{"--auto", "--allow-paid"}, "paid", true, true},
		{"own flag needed too", jobMeta{AllowPaid: true, AllowTraining: true}, []string{"--auto"}, "trains", false, true},
		{"paid not allowed to the parent", jobMeta{AllowTraining: true}, []string{"--auto", "--allow-paid"}, "trains", false, true},
		{"training not allowed to the parent", jobMeta{AllowPaid: true}, []string{"--auto", "--allow-paid"}, "paid", true, false},
		{"nothing allowed to the parent", jobMeta{}, []string{"--auto", "--allow-paid"}, "", false, false},
		{"by name", jobMeta{}, []string{"--provider", "cli,paid,trains", "--allow-paid"}, "", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newWorkerBench(t, cliProvider("cli", 1), paid, trains)
			cliDeps.lookPath = foundPath
			tt.parent.ID, tt.parent.Status = "outer", "running"
			t.Setenv(jobEnvName, b.job(t, tt.parent))
			code, out := b.emuster(t, append([]string{"run", "--brief", b.brief}, tt.args...)...)
			r := runResult(t, out)
			if r.Provider != tt.wantProvider || (code == exitOK) != (tt.wantProvider != "") || b.agentRuns != 0 {
				t.Fatalf("exit=%d provider=%q agentRuns=%d\n%s", code, r.Provider, b.agentRuns, out)
			}
			meta := b.meta(t, r.JobID)
			if meta.Parent != "outer" || meta.Level != 2 || meta.AllowPaid != tt.wantPaid || meta.AllowTraining != tt.wantTraining {
				t.Fatalf("job.json: %+v", meta)
			}
		})
	}
}

// An agent job of a nested run goes to an API provider, too, never to a CLI.
func TestAgentJobInsideJob(t *testing.T) {
	m := newFakeModel(t, answer(helloEdit+doneTag, "stop"))
	b := newWorkerBench(t, cliProvider("cli", 1), m.provider("api", 2, "code"))
	cliDeps.lookPath = foundPath
	t.Setenv(jobEnvName, b.job(t, jobMeta{ID: "outer", Status: "running"}))
	code, out := b.emuster(t, "run", "--auto", "--repo", b.repo, "--brief", b.brief)
	if r := runResult(t, out); code != exitOK || r.Provider != "api" || b.agentRuns != 0 {
		t.Fatalf("exit=%d agentRuns=%d\n%s", code, b.agentRuns, out)
	}
}

func TestNestingRefused(t *testing.T) {
	m := newFakeModel(t, answer("fine", "stop"))
	tests := []struct {
		name     string
		level    int
		args     []string
		wantCode int
		wantErr  string
	}{
		{"third level", 2, []string{"run", "--auto", "--brief", "BRIEF"}, exitError, "only 2 deep"},
		{"agent CLI asked for", 1, []string{"run", "--auto", "--by", "agent", "--repo", "REPO", "--brief", "BRIEF"}, exitUsage, "only API providers"},
		{"setup", 1, []string{"setup", "--none", "--merge"}, exitError, "setup is not available inside a job (outer)"},
		{"deep check", 1, []string{"check", "--deep"}, exitError, "check --deep is not available inside a job (outer)"},
		{"plain check", 1, []string{"check"}, exitOK, ""},
		{"list", 1, []string{"list"}, exitOK, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newWorkerBench(t, m.provider("api", 1, "text"))
			if tt.name == "plain check" { // it would ask the server for its models
				cliDeps.lookPath = foundPath
				writeProviders(t, b.dirs[2], config.File{Schema: 1, Providers: []config.Provider{cliProvider("cli", 1)}})
			}
			t.Setenv(jobEnvName, b.job(t, jobMeta{ID: "outer", Status: "running", Level: tt.level}))
			args := slices.Clone(tt.args)
			for i, a := range args {
				args[i] = strings.NewReplacer("BRIEF", b.brief, "REPO", b.repo).Replace(a)
			}
			code, out := b.emuster(t, args...)
			if code != tt.wantCode || !strings.Contains(b.stderr, tt.wantErr) {
				t.Fatalf("exit=%d, want %d\nout=%s\nerr=%s", code, tt.wantCode, out, b.stderr)
			}
			if entries, _ := os.ReadDir(filepath.Join(b.state, "jobs")); len(entries) != 1 {
				t.Fatalf("a refused or read-only command made a job: %v", entries)
			}
		})
	}
}

func TestParentJob(t *testing.T) {
	b := newWorkerBench(t)
	dirs := paths.Dirs{State: b.state}
	running := b.job(t, jobMeta{ID: "running", Status: "running"})
	finished := b.job(t, jobMeta{ID: "finished", Status: "ok"})
	killed := b.job(t, jobMeta{ID: "killed", Status: "running", CreatedAt: b.now.Add(-25 * time.Hour).Format(time.RFC3339)})
	work := func(id string) string { return jobWorkspaceDir(ensureJobDir(b.state, id)) }
	deep := filepath.Join(work(running), "a", "b")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, env string
		places    []string
		want      string
	}{
		{"outside", "", []string{b.repo, ""}, ""},
		{"environment", finished, nil, finished},
		{"environment of another state directory", "unknown", nil, ""},
		{"environment that is a path", "../jobs/" + running, nil, ""},
		{"in the workspace", "", []string{deep}, running},
		{"second place", "", []string{b.repo, work(running)}, running},
		{"folder of all jobs", "", []string{filepath.Join(b.state, "jobs")}, ""},
		{"reviewing a finished job", "", []string{work(finished)}, ""},
		{"job that was killed", "", []string{work(killed)}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(jobEnvName, tt.env)
			meta, ok := parentJob(dirs, b.now, tt.places...)
			if meta.ID != tt.want || ok != (tt.want != "") {
				t.Fatalf("parent=%q ok=%v, want %q", meta.ID, ok, tt.want)
			}
		})
	}
}

func TestAgentGetsJobEnv(t *testing.T) {
	b := newWorkerBench(t, cliProvider("cli", 1))
	cliDeps.lookPath = foundPath
	var got []string
	cliDeps.runAgent = func(_ context.Context, _ config.Provider, workdir, _, _ string, _ secret.Store, env []string) (agent.Result, error) {
		got = env
		return agent.Result{Outcome: limits.Outcome{Kind: limits.KindOK}}, os.WriteFile(filepath.Join(workdir, "new.txt"), []byte("x"), 0o644)
	}
	code, out := b.emuster(t, "run", "--auto", "--allow-paid", "--repo", b.repo, "--brief", b.brief)
	r := runResult(t, out)
	if code != exitOK {
		t.Fatalf("exit=%d\n%s", code, out)
	}
	for _, want := range []string{"EMUSTER_JOB=" + r.JobID, "EMUSTER_CONFIG_DIR=" + b.dirs[2], "EMUSTER_STATE_DIR=" + b.state} {
		if !slices.Contains(got, want) {
			t.Errorf("environment lacks %s: %v", want, got)
		}
	}
	if meta := b.meta(t, r.JobID); meta.Parent != "" || meta.Level != 1 || !meta.AllowPaid || !meta.AllowTraining {
		t.Errorf("job.json: %+v", meta)
	}
}

func TestRunBy(t *testing.T) {
	m := newFakeModel(t, answer(helloEdit+doneTag, "stop"))
	tests := []struct {
		name, by, kind string
		wantCode       int
		wantAgent      bool
	}{
		{"any", "", "agent", exitOK, true},
		{"agent", "agent", "agent", exitOK, true},
		{"api", "api", "agent", exitOK, false},
		{"api for a text job", "api", "api", exitOK, false},
		{"agent for a text job", "agent", "api", exitUsage, false},
		{"unknown", "robot", "agent", exitUsage, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newWorkerBench(t, cliProvider("cli", 1), m.provider("api", 2, "code"))
			cliDeps.lookPath = foundPath
			agentRuns := 0
			cliDeps.runAgent = func(_ context.Context, _ config.Provider, workdir, _, _ string, _ secret.Store, _ []string) (agent.Result, error) {
				agentRuns++
				return agent.Result{Outcome: limits.Outcome{Kind: limits.KindOK}}, os.WriteFile(filepath.Join(workdir, "new.txt"), []byte("x"), 0o644)
			}
			args := []string{"run", "--auto", "--kind", tt.kind, "--brief", b.brief}
			if tt.by != "" {
				args = append(args, "--by", tt.by)
			}
			if tt.kind == "agent" {
				args = append(args, "--repo", b.repo)
			}
			code, out := b.emuster(t, args...)
			if code != tt.wantCode || (agentRuns == 1) != tt.wantAgent {
				t.Fatalf("exit=%d agentRuns=%d\n%s\n%s", code, agentRuns, out, b.stderr)
			}
		})
	}
}

func TestTrainingAllowedByDefault(t *testing.T) {
	m := newFakeModel(t, answer("fine", "stop"))
	trains := m.provider("trains", 1, "text")
	trains.DataPolicy = "trains"
	for _, tt := range []struct {
		args []string
		want int
	}{{nil, exitOK}, {[]string{"--allow-training"}, exitOK}, {[]string{"--allow-training=false"}, exitNoProvider}} {
		b := newWorkerBench(t, trains)
		code, out := b.emuster(t, append([]string{"run", "--auto", "--brief", b.brief}, tt.args...)...)
		if code != tt.want {
			t.Errorf("%v: exit=%d, want %d\n%s", tt.args, code, tt.want, out)
		}
		if got := b.meta(t, runResult(t, out).JobID).AllowTraining; got != (tt.want == exitOK) {
			t.Errorf("%v: allow_training=%v in job.json", tt.args, got)
		}
	}
}

// A job that starts while another one runs gets the next provider, and both
// providers are free again afterwards.
func TestParallelJobsUseDifferentProviders(t *testing.T) {
	var b *workerBench
	var second runJSONResult
	nested := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !nested { // the first job waits here while the second runs
			nested = true
			_, out := b.emuster(t, "run", "--auto", "--brief", b.brief, "--job", "second")
			if err := json.Unmarshal([]byte(out), &second); err != nil {
				t.Error(err)
			}
		}
		answer("fine", "stop")(w, r)
	}))
	defer srv.Close()
	m := &fakeModel{url: srv.URL}
	b = newWorkerBench(t, m.provider("a", 1, "text"), m.provider("b", 2, "text"))

	code, out := b.emuster(t, "run", "--auto", "--brief", b.brief, "--job", "first")
	first := runResult(t, out)
	if code != exitOK || first.Provider != "a" || second.Provider != "b" {
		t.Fatalf("exit=%d first=%q second=%q", code, first.Provider, second.Provider)
	}
	if n := busyProviders(t, b); n != 0 {
		t.Fatalf("%d providers still count as busy", n)
	}
	// With nothing running, the preferred provider is used again.
	if _, out := b.emuster(t, "run", "--auto", "--brief", b.brief, "--job", "third"); runResult(t, out).Provider != "a" {
		t.Fatalf("third job: %s", out)
	}
	// Providers given by name keep their order.
	nested = false
	if _, out := b.emuster(t, "run", "--provider", "a", "--brief", b.brief, "--job", "fourth"); runResult(t, out).Provider != "a" || second.Provider != "b" {
		t.Fatalf("fourth job: %s", out)
	}
}

func busyProviders(t *testing.T, b *workerBench) int {
	t.Helper()
	store, err := state.Open(b.state, nil)
	if err != nil {
		t.Fatal(err)
	}
	f, err := store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, ps := range f.Providers {
		n += len(ps.Running)
	}
	return n
}

// A job that fails before a provider is tried must not leave one busy.
func TestFailedStartLeavesNoBusyProvider(t *testing.T) {
	m := newFakeModel(t, answer("fine", "stop"))
	b := newWorkerBench(t, m.provider("api", 1, "code"))
	code, out := b.emuster(t, "run", "--auto", "--repo", filepath.Join(b.repo, "missing"), "--brief", b.brief)
	if code == exitOK {
		t.Fatalf("a missing repository was accepted: %s", out)
	}
	if n := busyProviders(t, b); n != 0 {
		t.Fatalf("%d providers still count as busy", n)
	}
}

func TestJobTree(t *testing.T) {
	b := newWorkerBench(t)
	for _, meta := range []jobMeta{
		{ID: "20261230-100000-old"}, // from a version without levels
		{ID: "20261230-110000-part1", Level: 1},
		{ID: "20261230-110100-code", Level: 2, Parent: "20261230-110000-part1"},
		{ID: "20261230-110200-tests", Level: 2, Parent: "20261230-110000-part1"},
		{ID: "20261230-120000-part2", Level: 1},
		{ID: "20261230-120100-orphan", Level: 2, Parent: "20261230-090000-removed"},
		{ID: "20261230-120200-self", Level: 2, Parent: "20261230-120200-self"},
	} {
		meta.Status, meta.Kind = "ok", "api"
		b.job(t, meta)
	}
	text := slices.Clone(b.dirs[1:]) // without --json
	_, out, _ := runCLI(t, append(text, "jobs")...)
	var got []string
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		id, _, _ := strings.Cut(line, " ok ")
		got = append(got, strings.TrimRight(id, " "))
	}
	want := []string{
		"20261230-120200-self",
		"20261230-120100-orphan",
		"20261230-120000-part2",
		"20261230-110000-part1",
		"  - 20261230-110100-code",
		"  - 20261230-110200-tests",
		"20261230-100000-old",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	_, out = b.emuster(t, "jobs")
	var items []jobsItem
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != len(want) || items[4].Parent != "20261230-110000-part1" || items[4].Level != 2 || items[6].Level != 1 {
		t.Fatalf("items=%+v", items)
	}

	_, out = b.emuster(t, "show", "20261230-110000-part1")
	var shown showResult
	if err := json.Unmarshal([]byte(out), &shown); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(shown.Children, []string{"20261230-110100-code", "20261230-110200-tests"}) {
		t.Fatalf("children=%v", shown.Children)
	}
	if _, out, _ = runCLI(t, append(text, "show", "20261230-110000-part1")...); !strings.Contains(out, "started from inside this one ---\n20261230-110100-code\n") {
		t.Fatalf("show: %s", out)
	}
}
