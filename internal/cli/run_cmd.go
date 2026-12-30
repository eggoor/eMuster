package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eggoor/eMuster/internal/agent"
	"github.com/eggoor/eMuster/internal/api"
	"github.com/eggoor/eMuster/internal/config"
	"github.com/eggoor/eMuster/internal/dispatch"
	"github.com/eggoor/eMuster/internal/limits"
	"github.com/eggoor/eMuster/internal/secret"
	"github.com/eggoor/eMuster/internal/state"
	"github.com/eggoor/eMuster/internal/workspace"
)

type skipItem struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// maxChangesShown is how many changed files the text output of a run names.
const maxChangesShown = 20

type runJSONResult struct {
	JobID     string     `json:"job_id"`
	Status    string     `json:"status"`
	Kind      string     `json:"kind"`
	Provider  string     `json:"provider,omitempty"`
	Model     string     `json:"model,omitempty"`
	Providers []string   `json:"providers_tried,omitempty"`
	Reason    string     `json:"reason,omitempty"`
	Skipped   []skipItem `json:"skipped,omitempty"`
	ExitCode  int        `json:"exit_code"`
	Duration  string     `json:"duration,omitempty"`
	Changes   []string   `json:"changes,omitempty"`
	Response  string     `json:"response,omitempty"`
	JobDir    string     `json:"job_dir,omitempty"`
}

func runRun(args []string, g globalOptions, d deps, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("run", &g)
	var providerFlag string
	var auto bool
	var briefPath string
	var repo string
	var kind string
	var caps string
	var allowPaid bool
	var allowTraining bool
	var by string
	var jobName string
	var timeoutStr string
	fs.StringVar(&providerFlag, "provider", "", "comma-separated provider `IDS`, tried in order")
	fs.BoolVar(&auto, "auto", false, "pick providers automatically")
	fs.StringVar(&briefPath, "brief", "", "the brief: a Markdown `FILE` describing the task")
	fs.StringVar(&repo, "repo", "", "repository `DIR` an agent job works on a copy of")
	fs.StringVar(&kind, "kind", "", "`KIND` of job: agent (changes files, needs --repo) or api (text only)")
	fs.StringVar(&caps, "cap", "", "only providers with all these `CAPS`, e.g. code,review")
	fs.BoolVar(&allowPaid, "allow-paid", false, "also allow paid providers")
	fs.BoolVar(&allowTraining, "allow-training", true, "use providers that train on your data; --allow-training=false leaves them out")
	fs.StringVar(&by, "by", "", "`WHO` may do the job: agent (only agent CLIs) or api (only API providers); both if not given")
	fs.StringVar(&jobName, "job", "", "job `NAME` (added to the job id)")
	fs.StringVar(&timeoutStr, "timeout", "", "provider timeout as a Go `DURATION`, e.g. 30m")
	if err := parseFlags(fs, args); err != nil {
		fmt.Fprintln(stderr, err)
		return exitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "usage: emuster run (--provider a,b | --auto) --brief FILE [options]")
		return exitUsage
	}
	if briefPath == "" {
		fmt.Fprintln(stderr, "run: --brief is required")
		return exitUsage
	}
	if auto == (strings.TrimSpace(providerFlag) != "") {
		// either both set or neither set
		fmt.Fprintln(stderr, "run: specify exactly one of --provider or --auto")
		return exitUsage
	}
	if kind == "" {
		if repo != "" {
			kind = "agent"
		} else {
			kind = "api"
		}
	}
	if kind != "agent" && kind != "api" {
		fmt.Fprintln(stderr, "run: --kind must be agent or api")
		return exitUsage
	}
	if kind == "agent" && repo == "" {
		fmt.Fprintln(stderr, "run: --repo is required for agent jobs")
		return exitUsage
	}
	if by != "" && by != "agent" && by != "api" {
		fmt.Fprintln(stderr, "run: --by must be agent or api")
		return exitUsage
	}
	if by == "agent" && kind == "api" {
		fmt.Fprintln(stderr, "run: --by agent needs an agent job (--repo)")
		return exitUsage
	}
	timeout, err := parseDurationFlag(timeoutStr)
	if err != nil {
		fmt.Fprintln(stderr, "run:", err)
		return exitUsage
	}

	briefAbs, err := filepath.Abs(briefPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	briefData, err := os.ReadFile(briefAbs)
	if err != nil {
		fmt.Fprintf(stderr, "run: read brief: %v\n", err)
		return exitError
	}
	if repo != "" {
		repo, err = filepath.Abs(repo)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return exitError
		}
	}

	dirs, err := resolveDirs(g)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	cwd, _ := os.Getwd()
	parent, nested := parentJob(dirs, d.now(), cwd, repo)
	level := 1
	if nested {
		if level = parent.level() + 1; level > maxLevel {
			fmt.Fprintf(stderr, "run: job %s was itself started from inside a job; jobs can be nested only %d deep\n", parent.ID, maxLevel)
			return exitError
		}
		if by == "agent" {
			fmt.Fprintf(stderr, "run: inside a job (%s) only API providers can be used, not --by agent\n", parent.ID)
			return exitUsage
		}
		by = "api"
	}
	cat, ok := loadCatalog(dirs, g, d, stdin, stderr)
	if !ok {
		return exitError
	}
	store, err := openState(dirs, d)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	st := stateSnapshotOrEmpty(store)
	now := d.now().UTC()
	sec := d.newSecret(cat.Secrets, dirs.UserConfig, os.Getenv)

	req := dispatch.Request{
		Kind:           kind,
		Capabilities:   splitCSV(caps),
		AllowPaid:      allowPaid,
		AllowTraining:  allowTraining,
		By:             by,
		Nested:         nested,
		ForbidPaid:     nested && !parent.AllowPaid,
		ForbidTraining: nested && !parent.AllowTraining,
		HasSecret:      func(name string) bool { _, err := sec.Get(name); return err == nil },
	}
	if !auto {
		req.IDs = splitCSV(providerFlag)
	}
	candidates, skips, _ := selectedProviders(cat, st, req, d.lookPath, now)

	// Prepare job dir
	jobID := workspace.NewJobID(now, jobName)
	jobDir := ensureJobDir(dirs.State, jobID)
	if err := os.MkdirAll(jobDir, 0o700); err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	// copy brief
	jobBriefPath := filepath.Join(jobDir, "brief.md")
	if err := os.WriteFile(jobBriefPath, briefData, 0o600); err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}

	meta := jobMeta{
		ID:            jobID,
		CreatedAt:     now.Format(time.RFC3339),
		Kind:          kind,
		Repo:          repo,
		Status:        "running",
		BriefPath:     jobBriefPath,
		ExitCode:      exitError,
		Parent:        parent.ID,
		Level:         level,
		AllowPaid:     allowPaid && !req.ForbidPaid,
		AllowTraining: allowTraining && !req.ForbidTraining,
	}
	if err := saveJobMeta(jobDir, meta); err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}

	// Print job id first.
	if g.JSON {
		// In JSON mode we still need to make the job id discoverable early?
		// Spec says "always print the job id first (stderr in text mode)..." so only stderr in text mode.
	} else {
		fmt.Fprintln(stderr, jobID)
	}

	if len(candidates) == 0 {
		meta.Status = "no-provider"
		meta.Reason = "no provider available"
		meta.ExitCode = exitNoProvider
		_ = saveJobMeta(jobDir, meta)
		return emitRunResult(g, stdout, stderr, runJSONResult{
			JobID:    jobID,
			Status:   meta.Status,
			Kind:     kind,
			Reason:   meta.Reason,
			Skipped:  skipsToItems(skips),
			ExitCode: exitNoProvider,
			JobDir:   jobDir,
		})
	}

	if auto {
		candidates = reserve(store, candidates, jobID, timeout, d.now)
		// The attempt itself ends the booking; this is for a job that fails before.
		first := candidates[0].ID
		defer func() {
			_ = store.Update(func(f *state.File) error {
				f.Finish(first, jobID, d.now())
				return nil
			})
		}()
	}
	start := d.now()
	var result runJSONResult
	if kind == "agent" {
		result = runAgentJob(context.Background(), d, sec, store, candidates, repo, jobDir, jobBriefPath, timeout, jobEnv(dirs, jobID))
	} else {
		result = runAPIJob(context.Background(), d, sec, store, candidates, jobDir, jobBriefPath, timeout, now)
	}
	dur := d.now().Sub(start)
	result.JobID = jobID
	result.JobDir = jobDir
	result.Kind = kind
	if result.Duration == "" {
		result.Duration = formatDuration(dur)
	}

	// Update job.json
	meta.Status = result.Status
	meta.Provider = result.Provider
	meta.ProvidersTried = result.Providers
	meta.Reason = result.Reason
	meta.ExitCode = result.ExitCode
	meta.Duration = result.Duration
	meta.DurationMS = dur.Milliseconds()
	_ = saveJobMeta(jobDir, meta)

	return emitRunResult(g, stdout, stderr, result)
}

func emitRunResult(g globalOptions, stdout, stderr io.Writer, r runJSONResult) int {
	if g.JSON {
		if code := writeJSON(stdout, stderr, r); code != exitOK {
			return code
		}
		return r.ExitCode
	}
	if r.Response != "" {
		fmt.Fprintln(stdout, r.Response)
	}
	for _, s := range r.Skipped {
		fmt.Fprintf(stderr, "skipped %s: %s\n", s.ID, s.Reason)
	}
	if r.Provider != "" {
		if r.Model != "" {
			fmt.Fprintf(stderr, "provider: %s model: %s\n", r.Provider, r.Model)
		} else {
			fmt.Fprintf(stderr, "provider: %s\n", r.Provider)
		}
	}
	if n := len(r.Changes); n > maxChangesShown {
		fmt.Fprintf(stderr, "changes: %s and %d more\n", strings.Join(r.Changes[:maxChangesShown], ", "), n-maxChangesShown)
	} else if n > 0 {
		fmt.Fprintf(stderr, "changes: %s\n", strings.Join(r.Changes, ", "))
	}
	fmt.Fprintf(stderr, "status: %s\n", r.Status)
	if r.Reason != "" {
		fmt.Fprintf(stderr, "reason: %s\n", r.Reason)
	}
	fmt.Fprintf(stderr, "exit: %d\n", r.ExitCode)
	return r.ExitCode
}

func runAgentJob(ctx context.Context, d deps, sec secret.Store, store *state.Store, candidates []config.Provider, repo, jobDir, briefPath string, timeoutOverride time.Duration, env []string) runJSONResult {
	// Create workspace once? Spec: "agent jobs need --repo: `workspace.Create(repo, jobDir, opts)`, then `dispatch.Run`..."
	// "before falling back to the next provider, if `Changes()` is non-empty stop and report the partial changes..."
	// So one workspace, reused; if a provider leaves changes, stop.
	ws, err := workspace.Create(repo, jobDir, workspace.Options{})
	if err != nil {
		return runJSONResult{Status: "failed", Reason: "workspace create: " + err.Error(), ExitCode: exitFailed}
	}
	logPath := filepath.Join(jobDir, "output.log")
	w := &workerJob{d: d, sec: sec, store: store, ws: ws, jobDir: jobDir, briefPath: briefPath, timeout: timeoutOverride}
	defer w.close()

	var tried []string
	var lastReason string
	limitedOnly := true
	anyAttempt := false

	attempts, runErr := dispatch.Run(ctx, candidates, tracked(store, filepath.Base(jobDir), timeoutOverride, d.now, func(p config.Provider) (limits.Outcome, error) {
		tried = append(tried, p.ID)
		anyAttempt = true
		var outcome limits.Outcome
		var err error
		if p.Kind == "api" {
			outcome, err = w.run(ctx, p)
		} else {
			pp := p
			if timeoutOverride > 0 {
				pp.Timeout = timeoutOverride.String()
			}
			var res agent.Result
			res, err = d.runAgent(ctx, pp, jobWorkspaceDir(jobDir), briefPath, logPath, sec, env)
			outcome = res.Outcome
			if err == nil && res.ExitCode == 0 && (outcome.Kind == limits.KindLimit || outcome.Kind == limits.KindLogin) {
				changes, cerr := ws.Changes()
				if cerr == nil && len(changes) > 0 {
					outcome = limits.Outcome{Kind: limits.KindOK}
				}
			}
		}
		if err != nil && outcome.Kind == limits.KindOK {
			outcome = limits.Outcome{Kind: limits.KindOther, Reason: err.Error()}
		}
		// If the run produced an error but outcome classifies as limit/login, keep it.
		// Also attach exit code info if Other.
		if err != nil && outcome.Kind == limits.KindOther && outcome.Reason == "" {
			outcome.Reason = err.Error()
		}
		if outcome.Kind != limits.KindLimit && outcome.Kind != limits.KindLogin {
			limitedOnly = false
		} else {
			lastReason = outcome.Reason
		}
		// Another provider must not start over on top of partial changes. Only
		// API providers can go on from them, sharing the worker's conversation.
		stop := outcome.Kind == limits.KindLimit || outcome.Kind == limits.KindLogin
		if p.Kind == "api" {
			next := len(tried)
			handOver := stop && next < len(candidates) && candidates[next].Kind == "api"
			stop = err != nil && !handOver
		}
		if stop {
			changes, cerr := ws.Changes()
			if cerr == nil && len(changes) > 0 {
				return outcome, fmt.Errorf("%w: partial changes in the workspace", dispatch.ErrStop)
			}
		}
		return outcome, err
	}), store, d.now)
	_ = attempts

	// Recompute limitedOnly from attempts
	limitedOnly = len(attempts) > 0
	sawSuccess := false
	partial := false
	for _, a := range attempts {
		if a.Err == nil && a.Outcome.Kind == limits.KindOK {
			sawSuccess = true
			limitedOnly = false
			break
		}
		if a.Outcome.Kind == limits.KindLimit || a.Outcome.Kind == limits.KindLogin {
			lastReason = a.Outcome.Reason
			// keep limitedOnly true unless disproven
		} else {
			limitedOnly = false
		}
		if errors.Is(a.Err, dispatch.ErrStop) {
			partial = true
		}
	}
	if !anyAttempt {
		limitedOnly = false
	}

	if sawSuccess {
		last := attempts[len(attempts)-1]
		status := "ok"
		reason := ""
		changed, err := changedPaths(ws)
		if err == nil && len(changed) == 0 {
			status = "no_change"
			reason = "agent finished without changing the workspace"
		}
		return runJSONResult{Status: status, Provider: last.ProviderID, Model: w.model, Providers: tried, Reason: reason, ExitCode: exitOK, Duration: formatDuration(last.Duration), Changes: changed, Response: w.report}
	}
	if partial {
		// find last attempt
		last := attempts[len(attempts)-1]
		reason := "partial changes left in workspace; not falling back"
		if last.Outcome.Reason != "" {
			reason = reason + ": " + last.Outcome.Reason
		}
		changed, _ := changedPaths(ws)
		return runJSONResult{Status: "partial", Provider: last.ProviderID, Providers: tried, Reason: reason, ExitCode: exitFailed, Duration: formatDuration(last.Duration), Changes: changed}
	}
	if limitedOnly && len(attempts) > 0 {
		// all limited/login
		last := attempts[len(attempts)-1]
		if lastReason == "" {
			lastReason = last.Outcome.Reason
		}
		return runJSONResult{Status: "limited", Provider: "", Providers: tried, Reason: lastReason, Skipped: attemptSkips(attempts), ExitCode: exitAllLimited, Duration: formatDuration(last.Duration)}
	}
	// failed
	reason := "provider failed"
	if runErr != nil {
		reason = runErr.Error()
	} else if len(attempts) > 0 {
		last := attempts[len(attempts)-1]
		if last.Err != nil {
			reason = last.Err.Error()
		} else if last.Outcome.Reason != "" {
			reason = last.Outcome.Reason
		}
	}
	provider := ""
	if len(attempts) > 0 {
		provider = attempts[len(attempts)-1].ProviderID
	}
	dur := time.Duration(0)
	if len(attempts) > 0 {
		dur = attempts[len(attempts)-1].Duration
	}
	return runJSONResult{Status: "failed", Provider: provider, Providers: tried, Reason: reason, ExitCode: exitFailed, Duration: formatDuration(dur)}
}

// reserve orders automatically chosen candidates so that providers which other
// jobs use come later, and books the first for this job. Both happen in one
// update of the state, so that jobs started at the same moment see each other.
func reserve(store *state.Store, candidates []config.Provider, jobID string, timeout time.Duration, now func() time.Time) []config.Provider {
	_ = store.Update(func(f *state.File) error {
		at := now()
		candidates = dispatch.Spread(candidates, *f, at)
		f.Start(candidates[0].ID, jobID, at.Add(attemptLimit(candidates[0], timeout)))
		return nil
	})
	return candidates
}

// tracked wraps an attempt so that the provider counts as busy while it lasts.
func tracked(store *state.Store, jobID string, timeout time.Duration, now func() time.Time, attempt func(config.Provider) (limits.Outcome, error)) func(config.Provider) (limits.Outcome, error) {
	return func(p config.Provider) (limits.Outcome, error) {
		_ = store.Update(func(f *state.File) error {
			at := now()
			f.Start(p.ID, jobID, at.Add(attemptLimit(p, timeout)))
			return nil
		})
		defer func() {
			_ = store.Update(func(f *state.File) error {
				f.Finish(p.ID, jobID, now())
				return nil
			})
		}()
		return attempt(p)
	}
}

// attemptLimit returns the longest time that a provider can work on a job.
func attemptLimit(p config.Provider, timeout time.Duration) time.Duration {
	if timeout > 0 {
		return timeout
	}
	limit := p.TimeoutDuration()
	// An API provider's own timeout is for one request, but it gets as long for
	// an agent job as an agent CLI.
	if agentLimit := (config.Provider{Kind: "agent"}).TimeoutDuration(); limit < agentLimit {
		limit = agentLimit
	}
	return limit
}

// changedPaths lists the files that differ from the start of the job.
func changedPaths(ws *workspace.Job) ([]string, error) {
	changes, err := ws.Changes()
	paths := make([]string, 0, len(changes))
	for _, c := range changes {
		paths = append(paths, c.Path)
	}
	return paths, err
}

func runAPIJob(ctx context.Context, d deps, sec secret.Store, store *state.Store, candidates []config.Provider, jobDir, briefPath string, timeoutOverride time.Duration, now time.Time) runJSONResult {
	brief, err := os.ReadFile(briefPath)
	if err != nil {
		return runJSONResult{Status: "failed", Reason: "read brief: " + err.Error(), ExitCode: exitFailed}
	}
	var tried []string
	var responseText string
	var modelUsed string
	var cutOff string

	attempts, runErr := dispatch.Run(ctx, candidates, tracked(store, filepath.Base(jobDir), timeoutOverride, d.now, func(p config.Provider) (limits.Outcome, error) {
		tried = append(tried, p.ID)
		timeout := p.TimeoutDuration()
		if timeoutOverride > 0 {
			timeout = timeoutOverride
		}
		callCtx, cancel := contextWithTimeout(ctx, timeout)
		defer cancel()
		conn, err := connectAPI(callCtx, d, sec, store, p)
		if err != nil {
			return apiOutcome(d, store, p, err), err
		}
		resp, err := conn.chat(callCtx, "", []api.Message{{Role: "user", Content: string(brief)}})
		if err != nil {
			return apiOutcome(d, store, p, err), err
		}
		responseText = resp.Text
		modelUsed = conn.model
		if resp.CutOff() {
			cutOff = fmt.Sprintf("the answer was cut off at %d output tokens; ask for less or raise api.max_output_tokens of %s", conn.maxTokens(), p.ID)
		}
		// write response.md
		if err := os.WriteFile(filepath.Join(jobDir, "response.md"), []byte(resp.Text), 0o600); err != nil {
			return limits.Outcome{Kind: limits.KindOther, Reason: "write response: " + err.Error()}, err
		}
		return limits.Outcome{Kind: limits.KindOK}, nil
	}), store, d.now)
	_ = runErr

	// determine result
	limitedOnly := len(attempts) > 0
	var lastReason string
	for _, a := range attempts {
		if a.Err == nil && a.Outcome.Kind == limits.KindOK {
			if cutOff != "" {
				return runJSONResult{Status: "partial", Provider: a.ProviderID, Model: modelUsed, Providers: tried, Reason: cutOff, ExitCode: exitFailed, Duration: formatDuration(a.Duration), Response: responseText}
			}
			return runJSONResult{Status: "ok", Provider: a.ProviderID, Model: modelUsed, Providers: tried, ExitCode: exitOK, Duration: formatDuration(a.Duration), Response: responseText}
		}
		if a.Outcome.Kind == limits.KindLimit || a.Outcome.Kind == limits.KindLogin {
			lastReason = a.Outcome.Reason
		} else {
			limitedOnly = false
		}
	}
	if limitedOnly && len(attempts) > 0 {
		return runJSONResult{Status: "limited", Providers: tried, Reason: lastReason, Skipped: attemptSkips(attempts), ExitCode: exitAllLimited, Duration: formatDuration(attempts[len(attempts)-1].Duration)}
	}
	reason := "provider failed"
	provider := ""
	dur := time.Duration(0)
	if len(attempts) > 0 {
		last := attempts[len(attempts)-1]
		provider = last.ProviderID
		dur = last.Duration
		if last.Err != nil {
			reason = last.Err.Error()
		} else if last.Outcome.Reason != "" {
			reason = last.Outcome.Reason
		}
	}
	if runErr != nil && reason == "provider failed" {
		reason = runErr.Error()
	}
	return runJSONResult{Status: "failed", Provider: provider, Providers: tried, Reason: reason, ExitCode: exitFailed, Duration: formatDuration(dur)}
}

func skipsToItems(skips []dispatch.Skip) []skipItem {
	if len(skips) == 0 {
		return nil
	}
	out := make([]skipItem, 0, len(skips))
	for _, s := range skips {
		out = append(out, skipItem{ID: s.ID, Reason: s.Reason})
	}
	return out
}

func attemptSkips(attempts dispatch.Attempts) []skipItem {
	if len(attempts) == 0 {
		return nil
	}
	out := make([]skipItem, 0, len(attempts))
	for _, a := range attempts {
		reason := a.Outcome.Reason
		if reason == "" && a.Err != nil {
			reason = a.Err.Error()
		}
		out = append(out, skipItem{ID: a.ProviderID, Reason: reason})
	}
	return out
}
