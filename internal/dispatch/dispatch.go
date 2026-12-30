package dispatch

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/eggoor/eMuster/internal/config"
	"github.com/eggoor/eMuster/internal/limits"
	"github.com/eggoor/eMuster/internal/state"
)

// ErrStop, wrapped in the error of an attempt, keeps Run from trying the next
// provider. A limit or login outcome still disables the provider.
var ErrStop = errors.New("no fallback")

// Request describes which providers to select.
type Request struct {
	IDs           []string
	Kind          string
	Capabilities  []string
	AllowPaid     bool
	AllowTraining bool
	// By limits who does the job: "agent" for agent CLIs, "api" for API
	// providers, empty for both.
	By string
	// Nested is set for a job started from inside another one. That job's
	// permissions apply too: ForbidPaid and ForbidTraining cannot be lifted by
	// AllowPaid and AllowTraining.
	Nested         bool
	ForbidPaid     bool
	ForbidTraining bool
	MinStrength    int
	// HasSecret reports whether the named secret can be resolved. When nil, secrets are assumed present.
	HasSecret func(name string) bool
}

// Skip records why a provider was not selected.
type Skip struct {
	ID     string
	Reason string
}

// Attempt records one provider attempt.
type Attempt struct {
	ProviderID string
	Outcome    limits.Outcome
	Err        error
	Duration   time.Duration
}

// Attempts is the ordered list of attempts made by Run.
type Attempts []Attempt

// Select returns candidates in order and the reasons others were skipped.
func Select(cat config.Catalog, st state.File, req Request, lookPath func(string) (string, error), now time.Time) ([]config.Provider, []Skip) {
	if lookPath == nil {
		lookPath = func(string) (string, error) { return "", fmt.Errorf("not found") }
	}
	now = now.UTC()
	if len(req.IDs) > 0 {
		return selectExplicit(cat, st, req, lookPath, now)
	}
	return selectAuto(cat, st, req, lookPath, now)
}

func selectExplicit(cat config.Catalog, st state.File, req Request, lookPath func(string) (string, error), now time.Time) ([]config.Provider, []Skip) {
	var out []config.Provider
	var skips []Skip
	for _, id := range req.IDs {
		p, ok := cat.Get(id)
		if !ok {
			skips = append(skips, Skip{ID: id, Reason: "unknown id"})
			continue
		}
		if reason, ok := skipReason(p, true, st, req, lookPath, now); ok {
			skips = append(skips, Skip{ID: p.ID, Reason: reason})
			continue
		}
		out = append(out, p)
	}
	return out, skips
}

func selectAuto(cat config.Catalog, st state.File, req Request, lookPath func(string) (string, error), now time.Time) ([]config.Provider, []Skip) {
	type cand struct {
		p    config.Provider
		rate float64
		used time.Time
	}
	var cands []cand
	var skips []Skip
	for _, p := range cat.Providers {
		if reason, ok := skipReason(p, false, st, req, lookPath, now); ok {
			skips = append(skips, Skip{ID: p.ID, Reason: reason})
			continue
		}
		ps := st.Providers[p.ID]
		cands = append(cands, cand{p: p, rate: successRate(ps), used: ps.LastUsed})
	}
	sort.Slice(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if a.p.Order != b.p.Order {
			return a.p.Order < b.p.Order
		}
		if a.p.Strength != b.p.Strength {
			return a.p.Strength > b.p.Strength
		}
		if a.rate != b.rate {
			return a.rate > b.rate
		}
		if !a.used.Equal(b.used) {
			return a.used.Before(b.used)
		}
		return a.p.ID < b.p.ID
	})
	out := make([]config.Provider, 0, len(cands))
	for _, c := range cands {
		out = append(out, c.p)
	}
	return out, skips
}

// Spread moves candidates that other jobs are using behind idle ones, so that
// parallel jobs do not share one provider's limit. Only providers of the same
// kind and cost change places: a busy free provider never gives way to a paid
// one, nor an agent CLI to an API provider.
func Spread(candidates []config.Provider, st state.File, now time.Time) []config.Provider {
	type class struct{ kind, cost string }
	groups := map[class][]config.Provider{}
	for _, p := range candidates {
		c := class{p.Kind, p.Cost}
		groups[c] = append(groups[c], p)
	}
	for _, g := range groups {
		sort.SliceStable(g, func(i, j int) bool {
			return state.RunningJobs(st.Providers[g[i].ID], now) < state.RunningJobs(st.Providers[g[j].ID], now)
		})
	}
	out := make([]config.Provider, 0, len(candidates))
	for _, p := range candidates {
		c := class{p.Kind, p.Cost}
		out = append(out, groups[c][0])
		groups[c] = groups[c][1:]
	}
	return out
}

func successRate(ps state.ProviderState) float64 {
	if ps.Runs <= 0 {
		return 0.5
	}
	return float64(ps.Successes) / float64(ps.Runs)
}

func skipReason(p config.Provider, named bool, st state.File, req Request, lookPath func(string) (string, error), now time.Time) (string, bool) {
	if req.Kind != "" && p.Kind != req.Kind {
		if req.Kind != "agent" || p.Kind != "api" {
			return "kind", true
		}
		// An API provider does agent jobs through the built-in worker, which
		// sends it files of the repository. Auto selection must not do that
		// unless the user gave the provider the capability.
		if !named && !hasCapability(p.Capabilities, "code") {
			return "capability code missing", true
		}
	}
	if req.By != "" && p.Kind != req.By {
		switch {
		case req.Nested:
			return "agent CLI (a job inside a job may use only API providers)", true
		case p.Kind == "agent":
			return "agent CLI (--by api)", true
		default:
			return "API provider (--by agent)", true
		}
	}
	for _, cap := range req.Capabilities {
		if !hasCapability(p.Capabilities, cap) {
			return "capability " + cap + " missing", true
		}
	}
	cost := p.Cost
	if cost == "" {
		cost = "paid"
	}
	if cost == "paid" && req.ForbidPaid {
		return "paid (the job this one runs in does not allow it)", true
	}
	if cost == "paid" && !req.AllowPaid {
		return "paid (use --allow-paid)", true
	}
	dp := p.DataPolicy
	if dp == "" {
		dp = "unknown"
	}
	if dp == "trains" && req.ForbidTraining {
		return "trains on data (the job this one runs in does not allow it)", true
	}
	if dp == "trains" && !req.AllowTraining {
		return "trains on data (--allow-training=false)", true
	}
	strength := p.Strength
	if strength == 0 {
		strength = 3
	}
	if req.MinStrength > 0 && strength < req.MinStrength {
		return "strength", true
	}
	ps := st.Providers[p.ID]
	if !state.Available(ps, now) {
		until := ""
		if ps.DisabledTill != nil {
			until = ps.DisabledTill.UTC().Format(time.RFC3339)
		}
		reason := ps.Reason
		return fmt.Sprintf("disabled until %s: %s", until, reason), true
	}
	if p.Kind == "agent" {
		for _, exe := range p.Requires {
			if _, err := lookPath(exe); err != nil {
				return "missing " + exe, true
			}
		}
	}
	if req.HasSecret != nil {
		for _, name := range p.SecretNames() {
			if !req.HasSecret(name) {
				return "missing secret " + name, true
			}
		}
	}
	return "", false
}

func hasCapability(caps []string, want string) bool {
	for _, c := range caps {
		if c == want {
			return true
		}
	}
	return false
}

// Run tries candidates in order. It records every attempt in state,
// disables on Limit (until Outcome.DisableUntil(now)) and Login (24 h,
// reason "login required"), stops on Other and on ErrStop. It returns the
// attempts made.
func Run(ctx context.Context, candidates []config.Provider, attempt func(config.Provider) (limits.Outcome, error), store *state.Store, now func() time.Time) (Attempts, error) {
	if now == nil {
		now = time.Now
	}
	var attempts Attempts
	for _, p := range candidates {
		if err := ctx.Err(); err != nil {
			return attempts, err
		}
		start := now()
		outcome, err := attempt(p)
		dur := now().Sub(start)
		if dur < 0 {
			dur = 0
		}
		attempts = append(attempts, Attempt{
			ProviderID: p.ID,
			Outcome:    outcome,
			Err:        err,
			Duration:   dur,
		})

		// Record state for every attempt.
		at := now()
		success := err == nil && outcome.Kind == limits.KindOK
		if store != nil {
			_ = store.Update(func(f *state.File) error {
				f.Record(p.ID, success, at)
				switch outcome.Kind {
				case limits.KindLimit:
					f.Disable(p.ID, outcome.DisableUntil(at), outcome.Reason)
				case limits.KindLogin:
					f.Disable(p.ID, at.Add(24*time.Hour), "login required")
				}
				return nil
			})
		}

		switch {
		case err == nil && outcome.Kind == limits.KindOK:
			return attempts, nil
		case errors.Is(err, ErrStop):
			return attempts, err
		case outcome.Kind == limits.KindLimit:
			continue
		case outcome.Kind == limits.KindLogin:
			continue
		default:
			// Other failure: stop and report.
			if err != nil {
				return attempts, err
			}
			return attempts, fmt.Errorf("provider %s failed: %s", p.ID, outcome.Reason)
		}
	}
	return attempts, nil
}
