package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eggoor/eMuster/internal/config"
	"github.com/eggoor/eMuster/internal/secret"
)

func TestSecretWizard(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			t.Fatalf("path=%s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("authorization=%q", got)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"model-a"}]}`))
	}))
	defer srv.Close()
	root := t.TempDir()
	configDir, stateDir := filepath.Join(root, "config"), filepath.Join(root, "state")
	writeProviders(t, configDir, config.File{Schema: 1, Providers: []config.Provider{
		{ID: "b-paid", Kind: "api", Description: "Paid provider", Cost: "paid", Order: 1, API: &config.APISpec{BaseURL: srv.URL, Model: "model-a", Secret: "paid", KeysURL: "https://example.invalid/paid"}},
		{ID: "a-free", Kind: "api", Description: "Free provider", Cost: "free", DataPolicy: "no-training", Order: 2, API: &config.APISpec{BaseURL: srv.URL, Model: "model-a", Secret: "free", KeysURL: "https://example.invalid/free"}},
		{ID: "c-free", Kind: "api", Cost: "free", Order: 3, API: &config.APISpec{BaseURL: srv.URL, Model: "model-a", Secret: "later"}},
	}, Secrets: map[string]config.SecretSpec{}})
	store := &fakeSecretStore{}
	d := baseDeps(time.Now())
	d.newSecret = func(map[string]config.SecretSpec, string, func(string) string) secret.Store { return store }
	opened := ""
	d.openURL = func(url string) error { opened = url; return nil }
	withDeps(t, d)
	args := []string{"--config-dir", configDir, "--state-dir", stateDir, "secret", "wizard", "--free-only"}
	code, out, errOut := runCLIWithInput(t, "o\ntest-key\ns\n", args...)
	if code != exitOK {
		t.Fatalf("exit=%d out=%q err=%q", code, out, errOut)
	}
	if opened != "https://example.invalid/free" {
		t.Fatalf("opened=%q", opened)
	}
	if store.values["free"] != "test-key" {
		t.Fatalf("stored key not found")
	}
	if !strings.Contains(errOut, "a-free: stored and verified") || !strings.Contains(errOut, "c-free") {
		t.Fatalf("err=%q", errOut)
	}
	if strings.Contains(out+errOut, "test-key") {
		t.Fatalf("secret value leaked: out=%q err=%q", out, errOut)
	}
}

func TestSecretWizardDisablePersists(t *testing.T) {
	root := t.TempDir()
	configDir, stateDir := filepath.Join(root, "config"), filepath.Join(root, "state")
	writeProviders(t, configDir, config.File{Schema: 1, Providers: []config.Provider{{ID: "alpha", Kind: "api", Cost: "free", API: &config.APISpec{BaseURL: "http://127.0.0.1", Model: "m", Secret: "alpha"}}}})
	d := baseDeps(time.Now())
	d.newSecret = func(map[string]config.SecretSpec, string, func(string) string) secret.Store {
		return &fakeSecretStore{}
	}
	d.openURL = func(string) error { return nil }
	withDeps(t, d)
	args := []string{"--config-dir", configDir, "--state-dir", stateDir, "secret", "wizard", "--no-browser"}
	if code, _, errOut := runCLIWithInput(t, "d\n", args...); code != exitOK {
		t.Fatalf("exit=%d err=%q", code, errOut)
	}
	if code, out, errOut := runCLIWithInput(t, "", args...); code != exitOK || strings.Contains(errOut, "alpha —") {
		t.Fatalf("exit=%d out=%q err=%q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "secret-wizard-disabled.json")); err != nil {
		t.Fatal(err)
	}
}

// A provider declined with d stays out of later runs, but the wizard says so
// and --only brings it back.
func TestSecretWizardShowsDisabled(t *testing.T) {
	root := t.TempDir()
	configDir, stateDir := filepath.Join(root, "config"), filepath.Join(root, "state")
	api := func(id string) config.Provider {
		return config.Provider{ID: id, Kind: "api", Cost: "free", API: &config.APISpec{BaseURL: "http://127.0.0.1", Model: "m", Secret: id}}
	}
	writeProviders(t, configDir, config.File{Schema: 1, Providers: []config.Provider{api("alpha"), api("beta"), api("gamma"), api("stored"), api("zeta")}})
	if err := writeWizardDisabled(filepath.Join(stateDir, "secret-wizard-disabled.json"), map[string]bool{"alpha": true, "stored": true, "zeta": true}); err != nil {
		t.Fatal(err)
	}
	d := baseDeps(time.Now())
	d.newSecret = func(map[string]config.SecretSpec, string, func(string) string) secret.Store {
		return &fakeSecretStore{values: map[string]string{"stored": "x"}}
	}
	withDeps(t, d)
	const note = "not shown because you disabled them: alpha, zeta\n"
	tests := []struct {
		name     string
		input    string
		args     []string
		want     []string
		dontWant []string
	}{
		{name: "all", input: "s\ns\n", want: []string{"beta —", "gamma —", note, "--only"}, dontWant: []string{"alpha —", "stored", "zeta —"}},
		{name: "quit early", input: "q\n", want: []string{"beta —", note}, dontWant: []string{"gamma"}},
		{name: "input ends early", want: []string{"beta —", note}, dontWant: []string{"gamma"}},
		{name: "only the disabled one", input: "s\n", args: []string{"--only", "alpha"}, want: []string{"alpha —"}, dontWant: []string{"beta —", "not shown"}},
		{name: "only another one", input: "s\n", args: []string{"--only", "beta"}, want: []string{"beta —"}, dontWant: []string{"alpha"}},
		{name: "filtered out anyway", args: []string{"--tier", "trial"}, dontWant: []string{"alpha", "beta"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"--config-dir", configDir, "--state-dir", stateDir, "secret", "wizard", "--no-browser"}, tt.args...)
			code, out, errOut := runCLIWithInput(t, tt.input, args...)
			if code != exitOK || out != "" {
				t.Fatalf("exit=%d out=%q err=%q", code, out, errOut)
			}
			for _, w := range tt.want {
				if !strings.Contains(errOut, w) {
					t.Errorf("err=%q, want %q in it", errOut, w)
				}
			}
			for _, w := range tt.dontWant {
				if strings.Contains(errOut, w) {
					t.Errorf("err=%q, want no %q in it", errOut, w)
				}
			}
		})
	}
}

// A providers.json written before a key page was added to the built-in
// catalog lacks it, and setup's merge leaves existing entries alone.
func TestKeyPageFromBuiltinCatalog(t *testing.T) {
	const kado = "https://kado.so/dashboard/keys"
	tests := []struct {
		name string
		p    config.Provider
		want string
	}{
		{name: "old entry", p: config.Provider{ID: "kado", API: &config.APISpec{BaseURL: "https://api.kado.so/v1", Secret: "kado"}}, want: kado},
		{name: "other path on the same host", p: config.Provider{ID: "kado", API: &config.APISpec{BaseURL: "https://API.kado.so/v2/", Secret: "kado"}}, want: kado},
		{name: "configured page wins", p: config.Provider{ID: "kado", API: &config.APISpec{BaseURL: "https://api.kado.so/v1", Secret: "kado", KeysURL: "https://example.invalid/mine"}}, want: "https://example.invalid/mine"},
		{name: "same id, other service", p: config.Provider{ID: "kado", API: &config.APISpec{BaseURL: "https://example.invalid/v1", Secret: "kado"}}},
		{name: "needs no key", p: config.Provider{ID: "kado", API: &config.APISpec{BaseURL: "https://api.kado.so/v1"}}},
		{name: "not built in", p: config.Provider{ID: "mine", API: &config.APISpec{BaseURL: "https://api.kado.so/v1", Secret: "mine"}}},
		{name: "agent", p: config.Provider{ID: "kado", Kind: "agent"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := keyPage(tt.p); got != tt.want {
				t.Fatalf("keyPage()=%q want=%q", got, tt.want)
			}
		})
	}
}

func TestOldConfigOffersBuiltinKeyPage(t *testing.T) {
	const kado = "https://kado.so/dashboard/keys"
	root := t.TempDir()
	configDir, stateDir := filepath.Join(root, "config"), filepath.Join(root, "state")
	writeProviders(t, configDir, config.File{Schema: 1, Providers: []config.Provider{
		{ID: "kado", Kind: "api", Cost: "free", API: &config.APISpec{BaseURL: "https://api.kado.so/v1", Model: "m", Secret: "kado"}},
	}})
	d := baseDeps(time.Now())
	d.newSecret = func(map[string]config.SecretSpec, string, func(string) string) secret.Store {
		return &fakeSecretStore{}
	}
	opened := ""
	d.openURL = func(url string) error { opened = url; return nil }
	withDeps(t, d)
	dirs := []string{"--config-dir", configDir, "--state-dir", stateDir}
	// The empty line after o skips the provider before anything is sent.
	if code, _, errOut := runCLIWithInput(t, "o\n\n", append(dirs, "secret", "wizard")...); code != exitOK || !strings.Contains(errOut, "key: "+kado) {
		t.Fatalf("wizard: exit=%d err=%q", code, errOut)
	}
	if opened != kado {
		t.Fatalf("opened=%q", opened)
	}
	if code, out, errOut := runCLIWithInput(t, "", append(dirs, "secret", "missing")...); code != exitOK || !strings.Contains(out, kado) {
		t.Fatalf("missing: exit=%d out=%q err=%q", code, out, errOut)
	}
	if _, out, errOut := runCLIWithInput(t, "", append(dirs, "check", "--all")...); !strings.Contains(out, kado) {
		t.Fatalf("check: out=%q err=%q", out, errOut)
	}
}

func TestProviderTierFallback(t *testing.T) {
	tests := []struct {
		name string
		p    config.Provider
		want string
	}{
		{name: "explicit tier", p: config.Provider{Tier: "trial", Order: 200}, want: "trial"},
		{name: "permanent order", p: config.Provider{Order: 200}, want: "permanent"},
		{name: "renewable order", p: config.Provider{Order: 300}, want: "renewable"},
		{name: "trial order", p: config.Provider{Order: 400}, want: "trial"},
		{name: "unknown order", p: config.Provider{Order: 99}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := providerTier(tt.p); got != tt.want {
				t.Fatalf("providerTier()=%q want=%q", got, tt.want)
			}
		})
	}
}
