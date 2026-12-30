package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/eggoor/eMuster/internal/config"
	"github.com/eggoor/eMuster/internal/modelpick"
)

type awesomeProvider struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Cat              string `json:"cat"`
	Tier             string `json:"tier"`
	URL              string `json:"url"`
	BaseURL          string `json:"base_url"`
	Free             string `json:"free"`
	Limits           string `json:"limits"`
	Card             any    `json:"card"`
	OpenAICompatible bool   `json:"openai_compatible"`
	EvidenceURL      string `json:"evidence_url"`
	Checked          string `json:"checked"`
}

type awesomeModel struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	How      string `json:"how"`
}

var idRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
var trainRE = regexp.MustCompile(`train(s|ed|ing)? on|used to (train|improve)|for training|data sharing`)
var logRE = regexp.MustCompile(`\blog(s|ged|ging)?\b|\bretain(s|ed)?\b|\bcollect(s|ed)?\b|\bstore(s|d)?\b`)

// keylessRE matches offers that awesome-free-ai describes as usable without
// an API key; such providers get no secret, so eMuster can use them at once.
var keylessRE = regexp.MustCompile(`\bno (api )?key\b|without an api key|\banonymous(ly)?\b`)

// recommendedModels are the models awesome-free-ai itself recommends (see its
// examples/python_failover.py, guides/stack-free-tiers.md and the providers'
// own "free" texts).
var recommendedModels = map[string]string{
	"openrouter":   "openrouter/free",
	"kilo-gateway": "kilo-auto/free",
	"groq":         "openai/gpt-oss-120b",
	"nvidia-nim":   "qwen/qwen4-35b-a3b",
	// Named in its free text ("e.g. Gemini 3.8 Flash"). The "auto" pick chose
	// models/antigravity-preview-05-2026, which only serves the Interactions API.
	"google-ai-studio": "gemini-3.8-flash",
}

// notForCode lists the providers whose models did coding jobs badly, by id, each
// with a comment that says what was seen. They get text jobs only.
var notForCode = map[string]bool{}

// capabilitiesFor returns the capabilities of a provider. Every provider may do
// coding jobs until results show otherwise. "text" stays last: earlier catalogs
// had ["text", "review"], which setup's merge recognises and replaces, and an
// entry from which a user removes "code" must not look like that.
func capabilitiesFor(id string) []string {
	if notForCode[id] {
		return []string{"review", "text"}
	}
	return []string{"code", "review", "text"}
}

// recommendedKeyURLs maps provider ids to direct API-key creation pages.
// These override awesome-free-ai's landing URL when present.
var recommendedKeyURLs = map[string]string{
	"aihubmix":               "https://console.aihubmix.com/token",
	"aion-labs":              "https://api.aionlabs.ai/app/api-keys/",
	"amd-radeon-cloud":       "https://notebooks.amd.com/tokenlab",
	"anyapi":                 "https://dash.anyapi.ai/?page=api-keys",
	"axforge":                "https://axforge.ai/",
	"bazaarlink":             "https://bazaarlink.ai/keys",
	"beatapi":                "https://beatapi.io/dashboard/apikeys",
	"bf16":                   "https://bf16.ai/dashboard/keys",
	"bytez":                  "https://bytez.com/api/key",
	"cerebras":               "https://cloud.cerebras.ai/",
	"cohere":                 "https://dashboard.cohere.com/api-keys",
	"dahl-inference":         "https://inference.dahl.global/account#keys",
	"freeinference":          "https://freeinference.org/dashboard/keys",
	"gonka-broker":           "https://app.gonkabroker.com/api-keys",
	"google-ai-studio":       "https://aistudio.google.com/apikey",
	"groq":                   "https://console.groq.com/keys",
	"iflytek-spark-lite":     "https://console.xfyun.cn/services/cbm",
	"inception-labs":         "https://www.inceptionlabs.ai/",
	"inferbase":              "https://inferbase.ai/api-keys",
	"kado":                   "https://kado.so/dashboard/keys",
	"kilo-gateway":           "https://app.kilo.ai/profile",
	"kiosapi-id":             "https://kiosapi.id/dashboard/keys",
	"krafton-raon":           "https://raon-console.krafton.ai/api-keys",
	"liquid-ai":              "https://console.liquid.ai/dashboard/api-keys",
	"llm-kiwi":               "https://llm.kiwi/api-keys",
	"logfare":                "", // shut down on 2026-12-17
	"mixlayer":               "https://console.mixlayer.com/api-keys",
	"moark":                  "https://moark.com/dashboard/tokens",
	"modelscope":             "https://www.modelscope.ai/my/settings/token",
	"munito":                 "https://console.munito.ai/keys",
	"nous-portal":            "https://portal.nousresearch.com/orgs/",
	"novai":                  "https://aiapi-pro.com/dashboard",
	"novita":                 "https://novita.ai/settings/key-management",
	"nscale":                 "https://www.nscale.com",
	"nvidia-nim":             "https://build.nvidia.com/settings/api-keys",
	"openai":                 "https://platform.openai.com/api-keys",
	"openrouter":             "https://openrouter.ai/keys",
	"opentyphoon":            "https://playground.opentyphoon.ai/",
	"orcarouter":             "https://www.orcarouter.ai/console/token",
	"plugsky":                "https://plugsky.com/dashboard#keys",
	"public-ai":              "https://platform.publicai.co/settings/api-keys",
	"regolo-ai":              "https://regolo.ai/",
	"requesty":               "https://app.requesty.ai/api-keys",
	"routeway":               "https://routeway.ai/dashboard/api-keys",
	"sakura-ai-engine":       "https://secure.sakura.ad.jp/ai/",
	"siliconflow":            "https://cloud.siliconflow.cn/me/account/ak",
	"siliconflow-trial":      "https://cloud.siliconflow.com",
	"synap":                  "https://synap402.com/ai/account.html#keys",
	"tencent-cloud-tokenhub": "https://console.tencentcloud.com/tokenhub/apikey",
	"tinker":                 "https://tinker.thinkingmachines.ai/keys",
	"together":               "https://api.together.ai/settings/api-keys",
	"vercel-ai-gateway":      "https://vercel.com",
	"zhipu":                  "https://z.ai/manage-apikey/apikey-list",
	"zro":                    "https://zro.moonmath.ai/api-keys",
}

// knownEnvVars maps secret names to their conventional environment variable name.
var knownEnvVars = map[string]string{
	"openrouter":        "OPENROUTER_API_KEY",
	"groq":              "GROQ_API_KEY",
	"cerebras":          "CEREBRAS_API_KEY",
	"google-ai-studio":  "GEMINI_API_KEY",
	"openai":            "OPENAI_API_KEY",
	"cohere":            "COHERE_API_KEY",
	"together":          "TOGETHER_API_KEY",
	"nvidia-nim":        "NVIDIA_API_KEY",
	"siliconflow":       "SILICONFLOW_API_KEY",
	"novita":            "NOVITA_API_KEY",
	"requesty":          "REQUESTY_API_KEY",
	"vercel-ai-gateway": "AI_GATEWAY_API_KEY",
	"nscale":            "NSCALE_API_KEY",
	"zhipu":             "ZHIPU_API_KEY",
	"bytez":             "BYTEZ_API_KEY",
}

type candidate struct {
	p       awesomeProvider
	baseURL string
	index   int // input order among kept candidates
}

func convert(ps []awesomeProvider, ms []awesomeModel) (config.File, []string) {
	var warnings []string
	var candidates []candidate

	for _, p := range ps {
		if p.Cat != "llm" || !p.OpenAICompatible || strings.TrimSpace(p.BaseURL) == "" {
			continue
		}
		if !idRE.MatchString(p.ID) {
			warnings = append(warnings, fmt.Sprintf("skipping provider with invalid id %q", p.ID))
			continue
		}
		if !isHTTPURL(p.BaseURL) {
			warnings = append(warnings, fmt.Sprintf("skipping provider %q: base_url %q is not an http(s) URL", p.ID, p.BaseURL))
			continue
		}
		if strings.Contains(p.BaseURL, "{") || strings.Contains(p.BaseURL, "}") {
			warnings = append(warnings, fmt.Sprintf("skipping provider %q: base_url %q needs an account-specific value", p.ID, p.BaseURL))
			continue
		}
		candidates = append(candidates, candidate{p: p, baseURL: strings.TrimRight(strings.TrimSpace(p.BaseURL), "/"), index: len(candidates)})
	}

	// Group candidates by original id, preserving first-appearance order.
	idOrder := []string{}
	byID := map[string][]int{}
	for i, c := range candidates {
		if _, ok := byID[c.p.ID]; !ok {
			idOrder = append(idOrder, c.p.ID)
		}
		byID[c.p.ID] = append(byID[c.p.ID], i)
	}

	kept := make([]config.Provider, 0, len(candidates))
	taken := map[string]bool{}
	type key struct {
		id      string
		tier    string
		baseURL string
	}
	keptKeys := map[key]bool{}

	// Assign primary (winner) ids first to reserve them.
	winnerIdx := map[int]bool{}
	for _, id := range idOrder {
		indices := byID[id]
		best := indices[0]
		for _, idx := range indices[1:] {
			if tierRank(candidates[idx].p.Tier) < tierRank(candidates[best].p.Tier) {
				best = idx
			}
		}
		winnerIdx[best] = true
	}

	emit := func(idx int, id string) {
		c := candidates[idx]
		if taken[id] {
			warnings = append(warnings, fmt.Sprintf("skipping provider %q: id %q is already taken", c.p.ID, id))
			return
		}
		prov, warn := buildProvider(c.p, id, c.baseURL, ms)
		if warn != "" {
			warnings = append(warnings, warn)
		}
		taken[id] = true
		keptKeys[key{id: c.p.ID, tier: c.p.Tier, baseURL: c.baseURL}] = true
		kept = append(kept, prov)
	}

	// Emit all winners first so primary ids are reserved before suffixing.
	for _, id := range idOrder {
		for _, idx := range byID[id] {
			if winnerIdx[idx] {
				emit(idx, id)
				break
			}
		}
	}
	// Then emit non-winners in input order.
	for _, id := range idOrder {
		for _, idx := range byID[id] {
			if winnerIdx[idx] {
				continue
			}
			c := candidates[idx]
			k := key{id: c.p.ID, tier: c.p.Tier, baseURL: c.baseURL}
			if keptKeys[k] {
				warnings = append(warnings, fmt.Sprintf("skipping provider %q: duplicate entry", c.p.ID))
				continue
			}
			suffixID := c.p.ID + "-" + c.p.Tier
			if taken[suffixID] {
				warnings = append(warnings, fmt.Sprintf("skipping provider %q: id %q is already taken", c.p.ID, suffixID))
				continue
			}
			emit(idx, suffixID)
		}
	}

	sort.Slice(kept, func(i, j int) bool { return kept[i].ID < kept[j].ID })

	var secrets map[string]config.SecretSpec
	for _, p := range kept {
		if p.API == nil || p.API.Secret == "" {
			continue
		}
		if envVar, ok := knownEnvVars[p.API.Secret]; ok {
			if secrets == nil {
				secrets = make(map[string]config.SecretSpec)
			}
			secrets[p.API.Secret] = config.SecretSpec{Env: envVar}
		}
	}

	return config.File{Schema: 1, Providers: kept, Secrets: secrets}, warnings
}

func tierRank(tier string) int {
	switch tier {
	case "permanent":
		return 0
	case "renewable":
		return 1
	case "trial":
		return 2
	default:
		return 3
	}
}

func buildProvider(p awesomeProvider, id, baseURL string, ms []awesomeModel) (config.Provider, string) {
	order := 0
	cost := "free"
	warn := ""
	switch p.Tier {
	case "permanent":
		order = 200
	case "renewable":
		order = 300
	case "trial":
		order = 400
		cost = "paid"
	default:
		// An unknown tier could be a paid credit; never let it be used
		// without --allow-paid.
		order = 400
		cost = "paid"
		warn = fmt.Sprintf("provider %q has unknown tier %q; marked paid", p.ID, p.Tier)
	}

	policy := dataPolicy(p.Free, p.Limits)
	model := pickModel(p.ID, ms)
	secret := secretFor(p, id)

	return config.Provider{
		ID:           id,
		Kind:         "api",
		Description:  p.Name + ": " + p.Free,
		Capabilities: capabilitiesFor(id),
		Order:        order,
		Cost:         cost,
		Tier:         p.Tier,
		DataPolicy:   policy,
		API: &config.APISpec{
			BaseURL: baseURL,
			Model:   model,
			Secret:  secret,
			KeysURL: keysURLFor(p, id, secret),
		},
	}, warn
}

func isHTTPURL(raw string) bool {
	s := strings.TrimSpace(raw)
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

func keysURLFor(p awesomeProvider, id, secret string) string {
	if secret == "" {
		return ""
	}
	if u, ok := recommendedKeyURLs[id]; ok {
		return u
	}
	if u, ok := recommendedKeyURLs[p.ID]; ok {
		return u
	}
	if u := strings.TrimSpace(p.URL); isHTTPURL(u) {
		return u
	}
	return ""
}

// secretFor returns the secret name for a provider: its id, or "" when the
// offer needs no key.
func secretFor(p awesomeProvider, id string) string {
	if keylessRE.MatchString(strings.ToLower(p.Free + " " + p.Limits)) {
		return ""
	}
	return id
}

func dataPolicy(free, limits string) string {
	s := strings.ToLower(free + " " + limits)
	if trainRE.MatchString(s) {
		return "trains"
	}
	if logRE.MatchString(s) {
		return "may-log"
	}
	return "unknown"
}

func pickModel(providerID string, ms []awesomeModel) string {
	if model, ok := recommendedModels[providerID]; ok {
		return model
	}
	var candidates []string
	for _, m := range ms {
		if m.Provider != providerID {
			continue
		}
		if m.How == "$0 endpoint" || m.How == "free tier" {
			candidates = append(candidates, m.Model)
		}
	}
	if len(candidates) == 0 {
		return "auto"
	}
	if picked, ok := modelpick.Pick(candidates); ok {
		return picked
	}
	return "auto"
}

func run(args []string) error {
	fs := flag.NewFlagSet("genexample", flag.ContinueOnError)
	src := fs.String("src", "", "path to awesome-free-ai checkout")
	outPath := fs.String("out", "", "output path")
	extraPath := fs.String("extra", "", "hand-kept providers to add (default: extra_providers.json next to -out)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*src) == "" || strings.TrimSpace(*outPath) == "" {
		return fmt.Errorf("both -src and -out are required")
	}

	providers, err := readJSON[[]awesomeProvider](filepath.Join(*src, "data", "providers.json"))
	if err != nil {
		return fmt.Errorf("reading providers: %w", err)
	}
	models, err := readJSON[[]awesomeModel](filepath.Join(*src, "data", "models.json"))
	if err != nil {
		return fmt.Errorf("reading models: %w", err)
	}

	file, warnings := convert(providers, models)
	if *extraPath == "" {
		*extraPath = filepath.Join(filepath.Dir(*outPath), "extra_providers.json")
	}
	extra, err := readJSON[config.File](*extraPath)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return fmt.Errorf("reading extra providers: %w", err)
	default:
		var extraWarnings []string
		file, extraWarnings = addExtras(file, extra.Providers)
		warnings = append(warnings, extraWarnings...)
	}
	for _, w := range warnings {
		fmt.Fprintln(os.Stderr, w)
	}

	b, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling: %w", err)
	}
	b = append(b, '\n')
	if err := os.WriteFile(*outPath, b, 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", *outPath, err)
	}
	fmt.Fprintf(os.Stdout, "wrote %d providers to %s\n", len(file.Providers), *outPath)
	return nil
}

// addExtras adds the hand-kept providers that awesome-free-ai does not list.
// An extra provider replaces a generated one with the same id.
func addExtras(file config.File, extras []config.Provider) (config.File, []string) {
	var warnings []string
	byID := make(map[string]int, len(file.Providers))
	for i, p := range file.Providers {
		byID[p.ID] = i
	}
	for _, e := range extras {
		if i, ok := byID[e.ID]; ok {
			warnings = append(warnings, fmt.Sprintf("extra provider %q replaces the generated one", e.ID))
			file.Providers[i] = e
			continue
		}
		byID[e.ID] = len(file.Providers)
		file.Providers = append(file.Providers, e)
	}
	sort.Slice(file.Providers, func(i, j int) bool { return file.Providers[i].ID < file.Providers[j].ID })
	return file, warnings
}

func readJSON[T any](path string) (T, error) {
	var v T
	b, err := os.ReadFile(path)
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return v, fmt.Errorf("%s: %w", path, err)
	}
	return v, nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
