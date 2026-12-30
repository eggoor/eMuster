# eMuster: design

eMuster gathers the AI providers available to a user on a host (agent CLIs such as
OpenCode, Codex, Gemini CLI, Copilot CLI, Antigravity CLI, Claude Code or Grok Build,
and plain OpenAI-compatible HTTP APIs) into one pool, reports which of them can be
used right now, and runs a job on one of them. An orchestrating agent (for example a CodeProbe "Enhancer") splits a task
into subtasks and hands each one to `emuster run`.

Nothing host-specific lives in a project repository: the provider catalog,
secrets and rate-limit state belong to the host and the user.

## Goals and constraints

- One self-contained executable for Windows, macOS, Linux and the BSDs. Go 1.27,
  **standard library only** (no third-party modules), `CGO_ENABLED=0`.
- Works without any agent CLI installed: API providers need only HTTP.
- Never prints, logs or writes secret values. Secrets are referenced by name.
- No shell is involved in starting providers: commands are argv arrays, so the same
  catalog works on Windows and Unix.
- Every command has a human-readable output and a `--json` output for agents.
- Tests never touch the network, the real user config or real secret stores.

## Repository layout

```
cmd/emuster/main.go          entry point: os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
internal/version            Version string (set with -ldflags at release time, "dev" otherwise)
internal/paths              host/user/state directories per OS
internal/config             provider catalog types, loading, merging, validation
internal/state              per-provider runtime state (disabled_till, counters), file lock
internal/limits             detection of rate-limit / quota / login failures, reset times
internal/secret             secret resolution and storage per OS
internal/api                OpenAI-compatible chat client (streaming), ported from CodeProbe
internal/modelpick          choice of a chat model from a /models list (api.model "auto")
internal/workspace          isolated job copies, change detection, take, diff
internal/agent              running agent CLIs in a workspace
internal/worker             built-in agent: lets a model behind an API do agent jobs
internal/dispatch           provider selection and fallback
internal/catalog            built-in knowledge about known agent CLIs (detection, install recipes)
internal/config/genexample  maintainer tool: generates the built-in API catalog from awesome-free-ai
internal/setup              interactive setup: detect, offer installs, register providers
internal/cli                command-line parsing and output
scripts/install.sh          POSIX sh bootstrap (download, verify, install binary)
scripts/install.ps1         Windows PowerShell 5.1 bootstrap
scripts/test.sh             gofmt, go vet, go test, cross-build smoke
docs/                       user documentation, docs/orchestrators.md for agents
examples/thrifty-mode.md    standing instructions that make an expensive agent delegate via emuster
```

## Directories (internal/paths)

| | Unix-like (incl. macOS) | Windows |
|---|---|---|
| host config | `/etc/emuster` | `%ProgramData%\emuster` |
| user config | `$EMUSTER_CONFIG_DIR`, else `$XDG_CONFIG_HOME/emuster`, else `~/.config/emuster` | `$EMUSTER_CONFIG_DIR`, else `%APPDATA%\emuster` |
| state | `$EMUSTER_STATE_DIR`, else `$XDG_STATE_HOME/emuster`, else `~/.local/state/emuster` | `$EMUSTER_STATE_DIR`, else `%LOCALAPPDATA%\emuster\state` |

`EMUSTER_HOST_CONFIG_DIR` overrides the host directory (used by tests).

The program used to be called muster. Each variable falls back to its `MUSTER_` version,
and each default directory to the one named `muster` when only that one exists. Nothing is
moved or renamed.

API: `paths.Resolve(env func(string) string, goos string, home string, exists
func(string) bool) (Dirs, error)` with `Dirs{HostConfig, UserConfig, State string}`;
`paths.Default()` uses the real environment and file system. `Resolve` touches neither
itself and is fully unit-tested for both OS families (use `filepath`-independent joining
for the Windows case so tests pass on any host).

## Provider catalog (internal/config)

Files: `<host config>/providers.json` and `<user config>/providers.json`. Both are
optional. Entries are merged by `id`: a user entry replaces the host entry with the
same id completely; a user entry `{"id": "x", "remove": true}` removes host entry x.
`secrets` maps are merged by key, user over host.

```json
{
  "schema": 1,
  "providers": [
    {
      "id": "iceman",
      "kind": "agent",
      "description": "OpenCode with the Iceman free model",
      "capabilities": ["code", "review", "docs", "text"],
      "strength": 4,
      "order": 10,
      "cost": "free",
      "data_policy": "unknown",
      "requires": ["opencode"],
      "command": ["opencode", "run", "--standalone", "--auto", "-m", "{model}", "{prompt}"],
      "model": "opencode/iceman-free",
      "env": {"OPENROUTER_API_KEY": "secret:openrouter"},
      "timeout": "45m",
      "max_prompt_bytes": 60000,
      "limit_patterns": ["usage limit reached", "free usage limit"],
      "login_patterns": ["login required"]
    },
    {
      "id": "openrouter-flint",
      "kind": "api",
      "capabilities": ["text", "review"],
      "strength": 3,
      "order": 30,
      "cost": "free",
      "data_policy": "may-log",
      "api": {
        "base_url": "https://openrouter.ai/api/v1",
        "model": "recursive/flint-v1.1:free",
        "secret": "openrouter",
        "max_output_tokens": 8192,
        "temperature": 0.2
      },
      "timeout": "15m"
    }
  ],
  "secrets": {
    "zai": {"keychain_service": "opencode-zai"}
  }
}
```

Field rules:
- `id`: `^[a-z0-9][a-z0-9._-]{0,63}$`, unique.
- `kind`: `agent` (a CLI that edits files in a workspace) or `api` (a chat model behind
  an HTTP API: text in, text out, and agent jobs through the built-in worker).
- `capabilities`: free-form lowercase tags; the well-known ones are `code`, `review`,
  `docs`, `text`, `long-context`. On an API provider, `code` also lets `--auto` give it
  agent jobs, which send it repository files. All API providers of the built-in catalog
  have it until results show that a model is not up to it.
- `strength` 1..5 (default 3), `order` integer (lower = preferred, default 100).
- `cost`: `free` | `paid` (default `paid`, so an unknown provider is never used
  without permission). `data_policy`: `no-training` | `may-log` | `trains` | `unknown`
  (default `unknown`).
- Agent providers: `command` (argv array, required), optional `stdin`: `"prompt"`
  to pass the prompt on standard input instead of an argument, `requires`
  (executables that must be on PATH; default `[command[0]]`), `model`, optional
  `version_command` (argv array).
  Placeholders in `command` elements and `env` values: `{model}`, `{prompt}` (the
  brief text), `{prompt_file}` (absolute path of the brief file), `{workdir}`.
  When the prompt exceeds `max_prompt_bytes` (default 100000) or, on Windows, the
  command line would exceed 30000 characters, the run fails with a clear error unless
  the command uses `{prompt_file}` or `stdin`.
- `env`: environment variables added for the provider process. A value
  `secret:<name>` is resolved through internal/secret; anything else is literal.
- API providers: `api.base_url`, `api.model` required; `api.model` may be `"auto"`
  (`config.AutoModel`), see "Automatic model choice" below; `api.secret` optional (no
  Authorization header when absent); `api.max_output_tokens` default 8192;
  `api.temperature` optional; optional `api.system` (system prompt).
- `timeout`: Go duration, default 45m for agents (one job), 15m for APIs (one request).
- `limit_patterns`, `login_patterns`: case-insensitive Go regular expressions added
  to the built-in ones in internal/limits.
- `secrets`: optional per-secret overrides: `keychain_service` (macOS), `service`
  (secret-tool), `target` (Windows), `env` (an existing environment variable name to
  read first, e.g. `OPENROUTER_API_KEY`).

API: `config.Load(dirs paths.Dirs) (Catalog, []Problem, error)`, `Catalog{Providers
[]Provider; Secrets map[string]SecretSpec}`, `config.Validate(Catalog) []Problem`
(`Problem{Severity: "error"|"warning", Path, Message}`), `(Catalog).Get(id)
(Provider, bool)`. Unknown JSON fields are a warning, not an error. A missing file is
not an error; an unreadable or invalid one is (with the file path in the message).
`config.Save(path string, f File) error` writes with 0600 permissions, atomically
(temp file + rename), for setup. `config.Example() File` returns the API providers
embedded from `internal/config/example_providers.json`, used by `emuster setup`.
`config.SaveBytes` writes already encoded bytes the same way (setup's merge).

### Built-in catalog (internal/config/genexample)

`example_providers.json` is generated, never edited by hand:
`go run ./internal/config/genexample -src <awesome-free-ai checkout> -out internal/config/example_providers.json`.
From awesome-free-ai's `data/providers.json` and `data/models.json` it keeps the
entries with `cat` llm, `openai_compatible` true and a `base_url`, and maps them:
- `kind` api, `capabilities` code, review and text (without code for the ids in
  genexample's `notForCode`, which lists providers that did coding jobs badly; none yet),
  `description` "<name>: <free offer>".
- `order` 200 / 300 / 400 and `cost` free / free / paid for tier permanent /
  renewable / trial (`run --auto` must not spend one-time credit without `--allow-paid`;
  a deep check may use a little of it); an unknown tier is treated like trial, with a
  warning.
- `data_policy` from the offer and limits text: `trains` for "train on", "used to
  train/improve", "for training", "data sharing"; else `may-log` for log, retain,
  collect, store; else `unknown`.
- `api.model`: the model awesome-free-ai itself recommends (OpenRouter
  `openrouter/free`, Kilo `kilo-auto/free`, Groq `openai/gpt-oss-120b`, NVIDIA
  `qwen/qwen4-35b-a3b`, Google AI Studio `gemini-3.8-flash`); else `modelpick.Pick` over its $0 / free-tier model rows; else
  `"auto"`.
- `api.secret`: the provider's final id, or none when the text says no key is needed
  ("no key", "without an API key", "anonymous").
- `api.keys_url`: the page in genexample's `recommendedKeyURLs`, where an empty one means
  that no page is known; else the provider's own URL. A test fails when the generated
  file lacks a recommended page.
- Base URLs with placeholders such as `{account_id}` are skipped with a warning.
  Duplicate ids: the best tier keeps the id, a different offer becomes `<id>-<tier>`,
  identical duplicates are dropped.
- Providers awesome-free-ai does not list are kept by hand in
  `internal/config/extra_providers.json` (same format as providers.json; `-extra` picks
  another file, by default the one next to `-out`). They are added as written; an extra
  provider replaces a generated one with the same id, with a warning. Currently:
  OrcaRouter (`orcarouter`, model `deepseek/deepseek-v4.1-flash-1214-free`, secret
  `orcarouter`; its `orcarouter/free` router answered "quota" while this model worked).
- Output sorted by id.

### Automatic model choice (internal/modelpick)

`modelpick.Pick(ids []string) (string, bool)` ignores empty ids and ids containing a
non-chat marker (embed, rerank, tts, whisper, transcri, speech, audio, image, imagen,
dall-e, moderation, guard, ocr, video, veo, aqa, lyria, music, safety, detector, pii,
clip), then returns the smallest router id (last `/` segment exactly "free", e.g.
`openrouter/free`), else the smallest id containing "free", else the smallest id. For
a provider with `api.model` "auto", `run` uses the pick cached in state when it is
younger than 24 h, otherwise lists `/models`, picks and caches; a chat answer 404, or
400 mentioning "model", clears the cache. `check` always re-picks, caches, and reports
"model auto: <id>". The pick is a heuristic and can choose a model that is not free or
not a chat model; an explicit model id avoids that.

## State (internal/state)

File `<state>/state.json`:

```json
{"schema": 1, "providers": {"iceman": {
  "disabled_till": "2026-12-19T18:00:00Z", "reason": "rate limit",
  "runs": 12, "successes": 10, "failures": 2, "last_used": "2026-12-19T15:00:00Z",
  "model": "openrouter/free", "model_at": "2026-12-19T15:00:00Z",
  "last_test": "passed", "last_test_at": "2026-12-19T14:00:00Z",
  "running": {"20261219-145900-part1": "2026-12-19T15:44:00Z"}}}}
```

`model` / `model_at` hold the pick for an `api.model` "auto" provider
(`(*File).SetModel`, `(*File).ClearModel`, `state.CachedModel(ps, now, maxAge)`).
`last_test` (`passed` or `failed`) / `last_test_at` hold the result of the last deep
check (`(*File).RecordTest(id string, passed bool, at time.Time)`). A passed one also
clears `disabled_till` and `reason`: the provider has just answered. A deep check that
fails before the test job or chat, for example while listing models, counts as failed; one
that finds a program or secret missing tested nothing and keeps the earlier result.

`running` holds the jobs that use the provider now and until when each counts at most, in
case eMuster is killed (`(*File).Start(id, job, until)`, `(*File).Finish(id, job, now)`,
`state.RunningJobs(ps, now)`). The dispatcher spreads jobs by it; it blocks nothing.

- A provider is **available** when `disabled_till` is empty or not after now (UTC).
- `Disable(id, until, reason)` never replaces a later `disabled_till` with an earlier one.
- Updates are serialized, between goroutines by a mutex in `Store` and between processes
  with a lock file `<state>/state.lock` created with
  `O_CREATE|O_EXCL`; a lock older than 10 minutes is considered stale and removed;
  waiting for the lock gives up after 30 s with an error.
  Writes are atomic (temp file + rename). A missing state file means empty state.
- API: `state.Open(dir string, now func() time.Time) (*Store, error)`,
  `(*Store).Snapshot() (File, error)`, `(*Store).Update(func(*File) error) error`,
  `(*File).Disable(id string, until time.Time, reason string)`,
  `(*File).Record(id string, success bool, at time.Time)`,
  `Available(ps ProviderState, now time.Time) bool`.

## Limits (internal/limits)

`limits.Classify(text string, extra Patterns, now time.Time) Outcome` and
`limits.FromHTTP(status int, header http.Header, body []byte, extra Patterns, now time.Time) Outcome`.
`Outcome{Kind: OK|Limit|Login|Other, ResetAt time.Time (zero if unknown), Reason string}`;
`(Outcome).DisableUntil(now) time.Time` returns ResetAt or now+3h for Limit and now+24h for Login.
- Limit: HTTP 429 and 402, built-in phrases (`rate limit`, `usage limit`, `quota`,
  `insufficient balance`, `insufficient_quota`, `too many requests`,
  `free usage limit`, `capacity`, `overloaded`), plus provider `limit_patterns`.
- Request too large (`limits.TooLarge`: HTTP 413, or a 400 that names the context length
  or window): a Limit that resets after one minute. Another provider may take the
  request, and this one still takes smaller ones.
- Login: HTTP 401, HTTP 403 with auth wording, built-in phrases (`unauthorized`,
  `invalid api key`, `login required`, `not logged in`, `authentication`), plus
  `login_patterns`. Login is checked before Limit.
- Reset time, first match wins: `Retry-After` (seconds or HTTP date),
  `x-ratelimit-reset*` headers (epoch seconds, epoch ms, or Go-style durations like
  `1h2m3s`), text "reset(s) at <RFC 3339 or RFC 1123 time>", "try again in <N>
  (second|minute|hour)(s)" or "try again in <Go duration>". Reset times are UTC.
- Classify looks only at the last 8 KiB of the text.

## Secrets (internal/secret)

A secret is referenced by name (`[a-z0-9._-]+`).
`type Store interface { Get(name string) (string, error); Set(name string, value []byte) error; Where(name string) (string, error) }`
(`Where` names the source, e.g. "macOS Keychain service openrouter", never the value;
`ErrNotFound` when absent). `secret.New(spec map[string]config.SecretSpec, userConfigDir
string, env func(string) string) Store` builds the default chain:
1. `secrets.<name>.env` if set, then `EMUSTER_SECRET_<NAME>` (upper-cased, `.`/`-` -> `_`).
2. The OS store:
   - macOS: `security find-generic-password -s <service> -a <user> -w`, service =
     `keychain_service` or `<name>`.
   - Linux/BSD: `secret-tool lookup service <service> account <user>` when `secret-tool`
     is on PATH (service = `service` or `emuster:<name>`).
   - Windows: Credential Manager generic credential with target `target` or
     `emuster:<name>`, read with `CredReadW` (advapi32.dll via `syscall`, no cgo).
3. A file `<user config>/secrets/<name>` (trailing newline trimmed). On Unix it is
   refused with a clear error unless its permissions are 0600 or stricter.

After each default name, reading also tries the one from when the program was called
muster: `MUSTER_SECRET_<NAME>` and the store entry `muster:<name>`. `Set` always uses the
current name.

`Set`: macOS runs `security add-generic-password -U -s <service> -a <user> -w` with
`-w` as the last argument so that `security` prompts for the value itself (the
value never passes through argv); Linux with secret-tool runs `secret-tool store
--label=emuster:<name> service <service> account <user>` and writes the value to its
stdin; Windows uses `CredWriteW`; otherwise the file (0600). Values never appear in
argv, logs, errors or output. `secret.ReadHidden(in *os.File, out io.Writer, prompt
string) ([]byte, error)` reads without echo (Unix: `stty -echo` when stdin is a
terminal; Windows: `SetConsoleMode`).

### Secret export/import

`emuster secret export [--all] [--force] [--dry-run] [--passphrase-file PATH] FILE [NAME...]`
and `emuster secret import (--from-env | --dotenv PATH | --file PATH) [--dry-run] [--overwrite] [--passphrase-file PATH]`
(`--overwrite` is only valid with `--file`; `--from-env`/`--dotenv` keep their existing
behaviour). Export picks the named secrets or with `--all` every known secret
(`api.secret`, top-level `secrets` keys, agent `env` values of the form
`secret:<name>`), resolves effective values including environment overrides and
reports each source via `Where`, never values. Explicit missing names fail; `--all`
reports missing names and exports the rest. There is no plaintext export mode.

The bundle is a versioned JSON envelope, kind `emuster-secret-bundle`, version 1: a
PBKDF2-HMAC-SHA256 key (600000 iterations, random 16-byte salt, 32 bytes) encrypts
the payload with AES-256-GCM (random 12-byte nonce); envelope metadata is
authenticated as AAD. The payload is schema-1 entries sorted by name with base64
values; the envelope carries no plaintext metadata (no names, host or time). Limits:
16 MiB file, 8 MiB plaintext, 4096 entries, 1 MiB per value, 100000..5000000
iterations. A wrong passphrase and tampering give the same generic error. Bundles of the
kind `muster-secret-bundle`, from when the program was called muster, can still be read.

The passphrase is read without echo (confirmed on export; anything but empty is accepted) and
never passed in argv or the environment. Non-interactive use requires
`--passphrase-file PATH` (`-` reads stdin); on Unix that file must be 0600 or
stricter. Export refuses to overwrite `FILE` unless `--force`, writes atomically
(temp file + rename, 0600 on Unix; Windows relies on the user-directory ACL), and
does not support `-` as the destination. Import reads with the size limit, decrypts
and validates everything before any write; `--dry-run` never writes.

Import skips names that already exist unless `--overwrite` is given, writes through
`Store.Set` (OS keychain or fallback file, respecting `secrets` overrides), never
sets environment variables, reports names shadowed by the environment, and does not
verify keys over the network. OS stores are not transactional, so a backend failure
midway can leave earlier entries stored; rerunning the import is safe. Providers
config, agent CLI logins/OAuth and state are not part of a bundle. The export file
remains sensitive encrypted data.

## API client (internal/api)

Port of CodeProbe's `internal/inference` (OpenAI-compatible `/chat/completions` with
SSE streaming, usage, finish reason, HTTP error parsing, `/models` listing), trimmed
to what eMuster needs: `(*Client).Chat(ctx, Request) (Response, error)` and
`(*Client).Models(ctx) ([]string, error)`, `api.New(baseURL, key string, httpClient
*http.Client, userAgent string) *Client`. `Request{Model, System, Prompt string;
Messages []Message; MaxTokens int; Temperature *float64}`; `Messages`, a conversation of
`Message{Role, Content string}`, is sent instead of `Prompt` when it is not empty.
`Response{Text, Reasoning, FinishReason string; PromptTokens, CompletionTokens int}`;
`(Response).CutOff()` reports an answer that ended at the output token limit. HTTP
failures return `*HTTPError{Status int; Header http.Header; Body []byte}` so
internal/limits can classify them. An error that a provider sends inside its answer, after
HTTP 200, is an HTTPError too: its status is the code in it if that is 401, 402, 403, 413
or 429, otherwise 200. A `User-Agent: emuster/<version>` header is always sent (some
gateways block default client agents). Error bodies are kept up to 64 KiB, with the API
key redacted; successful bodies are read up to 64 MiB (room for SSE framing of well over
100,000 output tokens), and a larger one fails with an error instead of filling memory.

## Workspace (internal/workspace)

A job runs on an isolated copy of a source directory:
- File set: when `git` is on PATH and the source is a git work tree, the files listed
  by `git ls-files -co --exclude-standard`; otherwise every regular file except the
  directories `.git`, `node_modules`, `target`, `.venv`, `__pycache__` and anything
  matched by `Options.Exclude` globs (a glob matches the whole relative path or any
  single path element; it applies to the git file list too). Symlinks are copied as
  symlinks where the OS allows, else as files.
- `Create(src, jobDir string, opts Options) (*Job, error)` copies the files to
  `<jobDir>/work`, makes a second, untouched copy in `<jobDir>/base` (the "before"
  side of diffs, so a diff stays correct after the source changes), and writes
  `<jobDir>/base.json`: `source`, `created_at`, `exclude` (the `Options.Exclude`
  globs, so a reopened job ignores the same paths) and `files` (relative slash
  path -> SHA-256, size and mode). `Open(jobDir string) (*Job, error)` reopens it.
- `(*Job).Changes() ([]Change, error)`: added, modified, deleted files versus base,
  sorted by path. Ignored are excluded paths and the directories named above, but not
  one that held files when the job started: a repository may track files in `target`,
  and ignoring them would report them as deleted. `(*Job).List()` returns the files
  that Changes looks at, `(*Job).Ignored(rel)` whether it would miss a change to `rel`.
- `(*Job).Diff(w io.Writer) error`: unified diff with 3 lines of context (own
  Myers line diff) in git's format, so `git apply` accepts it: each file starts
  with `diff --git a/<p> b/<p>`; added and deleted files carry `new file mode` /
  `deleted file mode` and `--- /dev/null` / `+++ /dev/null`. Binary files and
  files over 2 MiB are reported as "Binary file <p> changed". The "before" side
  comes from `base/`; a job without `base/` falls back to the source file only
  while it still matches its base hash, else prints "base content unavailable for
  <p>".
- `(*Job).Take(src string, force bool) ([]Change, error)`: applies the changes to
  `src`. Refuses with `*ConflictError{Paths []string}` if any affected file in `src`
  no longer matches its base hash (or an added file already exists), unless `force`.
Jobs live in `<state>/jobs/<job-id>/` with `job.json` (provider, brief path,
source, status, times, outcome, permissions, parent job), `brief.md`, `output.log`, and for agent jobs
`work/`, `base/` and `base.json`. `response.md` holds the answer of an API job, or the
report of an agent job that the built-in worker did. Job ids:
`<UTC yyyymmdd-hhmmss>-<name or 6 random hex>`.

## Agent runner (internal/agent)

`Run(ctx, p config.Provider, workdir, briefPath, logPath string, secrets secret.Store,
env []string) (Result, error)`: expands placeholders, resolves `env` secrets,
checks `requires` with `exec.LookPath`, starts the command in `workdir` with the
extra environment, writes combined output to `logPath`, enforces `timeout` (kills the
whole process tree: process group on Unix, `taskkill /T /F /PID` on Windows). Once
the main process has exited, `Run` waits at most 10 s (`exec.Cmd.WaitDelay`) for
the output pipes to close; if a leftover child still holds them, the pipes are
closed, the exit still counts as the provider's own, and on Unix the rest of the
process group is killed (on Windows the leftovers are left alone, because the
exited PID may already belong to another process). It then classifies the tail of the output with internal/limits (only when the exit code is
non-zero or the output matches a limit/login pattern). `Result{ExitCode int;
Duration time.Duration; Outcome limits.Outcome; TimedOut bool}`.

## Built-in worker (internal/worker)

Lets a chat model behind an API provider do an agent job; eMuster itself is the agent.
The model answers with actions written as text, the worker carries them out in `work/`
and sends back the results, until the model reports that it is done. Text is used rather
than native tool calls because it works with every OpenAI-compatible provider and because
one reply can carry many actions: free quotas are counted in requests.

- `Start(job *workspace.Job, brief string, log io.Writer) (*Session, error)`,
  `(*Session).Run(ctx, chat Chat) (report string, err error)`, `(*Session).Close()`.
  `Chat` is `func(ctx, system string, conversation []api.Message) (api.Response, error)`.
  The session belongs to the job, not to a provider: after an error from `chat`, `Run`
  can be called with another provider's `chat` and goes on where the last one stopped.
- Actions: `<read path lines/>`, `<search pattern path/>`, `<list path/>`, `<edit path>`
  with pairs of `<old>` and `<new>` lines, `<write path>`, `<delete path/>`, and `<done>`
  with the report. A tag counts only at the start of a line. `prompt.go` is the system
  prompt that explains them.
- The first message holds the brief, the list of files (folders with counts when it
  gets too long), and the content of `AGENTS.md` and of the files the brief names by
  path, up to 64 KiB, which saves the request to ask for them.
- Every file access goes through an `os.Root`, so neither a path nor a symlink leads out
  of `work/`. `.git` and folders whose changes eMuster ignores are refused. Only UTF-8
  text up to 4 MiB; line endings and file modes are kept. No action runs a command.
- The old lines of an edit must occur exactly once. White space at line ends and an
  indentation that is wrong by the same amount on all lines are forgiven. An edit is
  made completely or not at all.
- `<done>` ends the job only if nothing in the same reply failed or asked for
  information and the report has at least 20 characters. A report that comes without a
  change is sent back once with the list of files that really changed, because some
  models report edits they only planned.
- Habits of common models are tolerated, because each would cost a request: tool calls
  written as text (Qwen, GLM), an edit without its closing tag or sent twice, questions
  asked only in the reasoning (gpt-oss).
- Bounds: 20 requests per job, 3 replies in a row without a usable action, 96 KiB of
  results per message. When the conversation exceeds 400 KiB, or a provider calls it too
  large, the oldest results and then the file contents in the first message are dropped.
- Known limit: a file cannot get a line that ends with `</write>`, or, in an edit, with
  `</edit>`, `</old>` or `</new>`.

`internal/cli` supplies `chat`. It sends a request again when the provider names the end
of its limit, as long as the waits take no more than 2 minutes in all (a per-minute
quota), and up to twice after a limit without a known end, a server error, an error inside
the answer or a lost connection. Then the provider's attempt ends and the dispatcher
decides. `timeout` applies to each request; an attempt may take as long as an agent CLI
(45m, or `--timeout`).

## Dispatcher (internal/dispatch)

`Select(cat config.Catalog, st state.File, req Request, lookPath func(string) (string, error), now time.Time) ([]config.Provider, []Skip)`
returns candidates in order and the reasons others were skipped (`Skip{ID, Reason}`).
`Request{IDs []string; Kind string; Capabilities []string; AllowPaid, AllowTraining bool;
By string; Nested, ForbidPaid, ForbidTraining bool; MinStrength int;
HasSecret func(name string) bool}`. Filtering:
kind (an API provider also passes for agent jobs if it is named in IDs or lists `code`,
else its reason is "capability code missing": the job sends it repository files, which
`--auto` must not do unasked), By (the kind of provider: `agent` or `api`, empty for
both), all capabilities present, `cost` paid only with
AllowPaid, `data_policy` `trains` only with AllowTraining, neither if the outer job of a
nested one forbids it, strength, availability in
state, agent `requires` found by lookPath, and last, providers with a secret that
HasSecret reports missing ("missing secret <name>"; a nil HasSecret assumes present).
`(config.Provider).SecretNames()` lists them: `api.secret`, or for an agent the
`secret:<name>` values in `env`.
`run` sets HasSecret from the secret store, so unconfigured providers never stop a run.
Order: explicit IDs in the given order; otherwise `order`, then higher `strength`, then
success rate (successes/runs, unknown = 0.5), then the one not used for longest, then id.
`Spread(candidates, st, now)` reorders automatically chosen candidates when a job starts:
within a kind and cost, providers that fewer jobs use come first. The places of each kind
and cost stay, so a busy free provider never gives way to a paid one or an agent CLI to an
API provider. `run` does this and books the first candidate in one state update, so that
jobs started at the same moment see each other. `Run(ctx, candidates, attempt
func(config.Provider) (limits.Outcome, error), store *state.Store, now func() time.Time)
(Attempts, error)` tries candidates in order: success -> stop; Limit -> `Disable` until
`Outcome.DisableUntil`, try the next; Login -> disable 24 h with reason "login
required", try the next; Other failure -> stop and report. An attempt whose error wraps
`ErrStop` also stops the run, after the provider was disabled as usual. State counters
are updated after every attempt. An agent job goes on to the next provider only if the
previous attempt left no changes; otherwise the run stops and reports the partial
changes. The exception is a limit between two API providers: the built-in worker goes on
with the same workspace and conversation. An agent that exits 0 and left changes is a
success even when its output matches a limit or login pattern (agents often quote such
phrases in their summaries); exit 0 without changes still counts as a limit or login.

## Commands (internal/cli)

Global flags (before or after the command): `--json`, `--config-dir`,
`--state-dir`. Exit codes: 0 ok, 2 usage, 3 no provider available, 4 all
candidates limited, 5 provider failed, 6 conflict on take, 1 other.

- `emuster version`, `emuster help [command]`. `emuster help` (and a bare `emuster`, which
  exits 2) prints a short description of eMuster, a getting-started and typical-job
  example, and the commands in workflow order. `emuster help COMMAND`,
  `emuster COMMAND --help` and `-h` print the command's synopsis, description and its
  own flags; the flag list comes from running the command's flag set with `-h`
  (`internal/cli/help.go`), so it always matches the code.
- `emuster paths` — the resolved directories.
- `emuster list [--all]` — providers with kind, capabilities, cost, data policy,
  availability (`available`, `disabled until <t>: <reason>`, `missing <exe>`),
  sorted like the dispatcher: `order`, then higher `strength`, then id (the
  success-rate tie-break is left out so the listing stays stable). Providers with a
  secret that cannot be resolved show `missing secret <name>`.
- `emuster check [--deep] [--verbose] [ids...]` — human output: a passing provider is
  one short line, `ready to serve` when a deep check really ran it (`checkItem.Tested`).
  Otherwise the line says what state knows: `disabled until <t>: <reason>`, `set up,
  test passed <age> ago` or `test failed <age> ago` from the last deep check, or `set up,
  not tested (--deep tests it)`. None of these changes the exit code. `--verbose` adds
  the details below. Other results print verdict and details. JSON keeps `result` `ok`
  plus `detail` and `tested`, and has `last_test`, `last_test_at` and `disabled` when
  known. Agent: an error if the command has neither `{prompt}` nor
  `{prompt_file}` (anywhere in an argument) and `stdin` is not `prompt`, since the
  brief would never reach the agent; then each program in `requires` (by default
  the command's first word) looked up on PATH, reported as `<program> found at <path>`
  or `<program> not found on PATH`, then its `env` secrets (`missing-secret` when one is
  not stored), and optional `version_command`; with `--deep`
  a test job "Reply with OK." in a temporary folder, reported as
  `test job ("Reply with OK.") finished in <time>, exit 0`. The detail column always
  says what passed: for API providers where the key was found (`key in <store>` or
  `no key needed`), `<model> is in the model list` (or `model auto: <id>, picked from
  N listed models`) and, with `--deep`, `test chat ("Reply with OK.") answered in
  <time>: "<first 40 characters of the reply>"`; api: secret present, `GET /models` lists the model; `--deep`
  sends a one-line chat request. `--deep` without ids tests every agent and API provider
  that is set up, paid ones too, after a note on stderr. Four providers are checked at a
  time (`checkProviders`), each for at most 3 minutes, so that a CLI waiting for a login
  cannot hold up the rest. Updates state on limit/login outcomes. Exit 1 if
  any result is not `ok`; `missing-secret` counts only when the provider was named,
  so a plain `emuster check` passes with unconfigured providers. Model ids
  match with or without a `models/` prefix (Gemini's endpoint reports
  `models/<id>`).
- `emuster run (--provider id[,id...] | --auto) --brief FILE [--repo DIR] [--kind
  agent|api] [--by agent|api] [--cap code,...] [--allow-paid] [--allow-training=false]
  [--job NAME] [--timeout D]` — `--kind` is the kind of job, `--by` the kind of provider
  that may do it. Providers that train are allowed by default, paid ones are not. Agent
  jobs need `--repo`; API jobs write the answer to
  `<job>/response.md` and print it, and so does an agent job done by an API provider
  with the model's report. Prints the job id and outcome, for agent jobs the changed
  files (`changes` in JSON), and for API providers the model used (`model` in JSON,
  `provider: <id> model: <id>` on stderr). Status `partial` (exit 5): an agent job
  stopped with changes in its workspace, or an answer was cut off at the output token
  limit (what arrived is still printed and saved). When no
  provider can run, the output lists under `skipped` each provider passed over and
  why (filtered out, disabled, missing executable); when every candidate was
  limited, `skipped` lists each attempt with its limit or login reason. An agent
  job that succeeds but leaves the workspace unchanged has status `no_change` (reason
  `agent finished without changing the workspace`, exit 0, no fallback).
- `emuster jobs`, `emuster show JOB`, `emuster diff JOB`, `emuster take JOB [--force]`,
  `emuster clean [JOB | --older-than D]`. `jobs` prints the newest first and nested jobs
  indented under their parent, oldest first; one whose parent was removed counts as a job
  without a parent. Its JSON stays a flat list, newest first, with `parent` and `level`.
  `show` names the jobs started from inside the job (`children` in JSON). `clean JOB` removes that job;
  `--older-than D` removes every job older than D. Both refuse a job whose job.json
  says running and is younger than 24 h. A bare `clean` removes only finished jobs:
  taken, API jobs, agent jobs without a workspace or without changes, and running
  jobs older than 24 h. It keeps, and lists under `kept` with a reason, running jobs,
  agent jobs whose changes are not taken, and jobs whose job.json cannot be read.
- `emuster secret set [--no-check] NAME` stores a key and, by default, verifies it with
  `GET /models`; `emuster secret where NAME` reports where a key was found, never its
  value. `emuster secret wizard [--free-only] [--tier TIER] [--no-browser] [--only IDS]` walks through
  missing API keys with free providers first, optionally filters by catalog tier or IDs,
  opens each provider's `keys_url` on request, stores the pasted key, and verifies it.
  Providers declined with `d` are excluded in later runs
  using `secret-wizard-disabled.json` in the state directory; the wizard names them at
  the end, and `--only` with their ID shows them again. The wizard, `secret missing` and
  `check` take a `keys_url` that the user's entry lacks from the built-in catalog, if
  both use the same API host (setup's merge does not change existing entries).
  `emuster secret export [--all] [--force] [--dry-run] [--passphrase-file PATH] FILE [NAME...]`
  and `emuster secret import (--from-env | --dotenv PATH | --file PATH) [--dry-run]
  [--overwrite] [--passphrase-file PATH]` write and read the encrypted bundle
  described under Secrets (`--overwrite` only with `--file`). They report each
  secret's source or status, never values; export writes no plaintext metadata, and
  import writes nothing until the bundle is fully decrypted and validated.
- `emuster setup [--dry-run] [--merge | --overwrite | --skip-config] [--yes-all | --only a,b | --none] [--no-check]` — see Setup.

### Jobs inside jobs (internal/cli/nesting.go)

An agent CLI may run emuster from inside its job, so that it can lead API workers (see
docs/orchestrators.md, Three levels). `job.json` records `parent`, `level` (1 without a
parent), `allow_paid` and `allow_training`. Limits for a nested job:
- at most 2 levels (`maxLevel`); `run` from inside a level 2 job exits 1;
- API providers only (By `api`, Nested); `--by agent` exits 2;
- no permission that the parent job lacks (ForbidPaid, ForbidTraining); `job.json` holds
  the permissions that remain;
- `setup` and `check --deep` are refused with exit 1, since they start agent CLIs and
  paid providers.

The agent runner passes `EMUSTER_JOB=<job id>` to the agent, and the host config, user
config and state directories as `EMUSTER_*_DIR`, so that a nested emuster uses the same
ones even when they were given as flags. `parentJob` finds the outer job by `EMUSTER_JOB`
if the state directory has a job with that id. If not, for agent CLIs that do not pass
their environment on, it looks whether the current directory or `--repo` is inside the
folder of a job that is running (by `job.json`, and younger than 24 h); a finished job does
not count there, because its result is reviewed in its folder. This is a guard against
mistakes, not a security boundary: an agent can unset the variable.

A command that needs the provider catalog (`list`, `check`, `run`, `secret missing`,
`secret wizard`, `secret import` from the environment, `secret export --all`), and a bare
`emuster`, says on stderr when neither the host nor the user has a `providers.json`
(`config.Exists`). On a terminal, and without `--json`, it asks `Run "emuster setup" now?
[y/N]`, runs setup on yes, with all its output on stderr because stdout belongs to the
command, and then goes on with the command; a failed setup ends it with exit 1. The null
device is not a terminal. Otherwise it prints `Run "emuster setup" to create one.` and goes on with an empty
catalog. `check --deep` runs that setup with `--no-check`, since it tests everything itself.

## Setup (internal/catalog, internal/setup)

`internal/catalog` knows the agent CLIs eMuster can use: id, executable name,
version command, login command, docs URL, data-policy note, a provider template,
the `GOOS/GOARCH` platforms where it does not run (with the reason; setup offers no
install there and prints the reason instead), and install recipes per OS / package manager (`brew`, `winget`, `scoop`, `npm`,
official installer). Each recipe records its source URL and a `checked` date;
recipes are data only.
`emuster setup` first loads the host and user config and stops with exit 1, writing
nothing, if either cannot be read or parsed (it would otherwise rewrite the user file
without the parts it could not read). Then it writes the built-in catalog,
`builtinCatalog()` = the agent templates of `catalog.All()` followed by
`config.Example()`, to the user `providers.json` (`internal/cli/setup_config.go`):
- no file: writes the catalog (action `created`);
- a file: asks `Merge, overwrite or skip? [M/o/s]` (empty or unrecognised answer
  merges; `--merge` / `--overwrite` / `--skip-config` answer in advance, and are
  mutually exclusive). Skip leaves the file as it is (`skipped`, also with
  `--dry-run`); setup then goes on with detection and installs. Merge works on the raw JSON: it appends
  the built-in providers whose id is not in the file's `providers` array (a
  `{"id", "remove": true}` entry counts as present), replaces old defaults
  (`oldDefaults`: a built-in provider whose fields still have the values of an earlier
  catalog gets the new ones; an entry in which the user changed one of them keeps them
  all) and keeps every other byte of
  meaning, unknown fields and `secrets` included; top-level keys come out sorted
  (`merged`, or `unchanged` with nothing to add or update, in which case the file is not
  rewritten). Overwrite renames the file to `providers.json.bak-YYYYMMDD-HHMMSS`,
  refusing if that name exists, then writes the catalog (`overwritten`);
- `--dry-run` writes nothing and reports `would-create` or `would-ask`.
With `--json` every human line, prompts included, goes to stderr and stdout carries
only the summary, whose `config` field holds `path`, `action`, `backup`, `added` and
`updated`.
Then it:
1. Detects installed CLIs (with versions), Node.js/npm and package managers. With npm
   it also asks `npm config get prefix` where `npm install -g` writes
   (`<prefix>/lib/node_modules`, `<prefix>\node_modules` on Windows) and probes that
   folder, or its nearest existing parent, by creating and removing a temporary file.
   If it cannot write there, the report says so and npm recipes are skipped, with a
   hint (nvm, or a user prefix), in favour of the CLI's next recipe.
2. For each missing CLI prints the exact commands, their source and prerequisites,
   and asks `Install? [y/N]` (default No). `--dry-run` only prints the plan.
3. Runs the chosen recipe without a shell (argv), user-level where possible, never
   adds `sudo` itself; a recipe that needs elevation is shown, not run. After a
   recipe succeeds and the executable is on PATH, runs the CLI's version command;
   if that fails, reports `installed, but it does not run: <reason>`.
4. For each CLI installed in this run that runs, offers to start its login command
   interactively; never enters credentials. CLIs that were already installed are
   assumed to be logged in and are not asked about.
5. Records what it installed in `<state>/installed.json` for later removal.
6. Ends with a deep check (see `emuster check --deep`) of every configured provider that is
   set up: agents whose programs are on PATH and API providers, both only with their
   secrets stored. Disabled providers are included, since passing enables them. A provider
   that fails does not change setup's exit code. `--no-check` and `--dry-run` leave this
   out; with `--json` the results are in `checks`.

## Bootstrap scripts

`scripts/install.sh` (POSIX sh) and `scripts/install.ps1` (PowerShell 5.1) detect
OS and CPU, download `emuster_<os>_<arch>[.exe]` and `SHA256SUMS` from the GitHub
release (or from `EMUSTER_DOWNLOAD_BASE`), verify the checksum (`sha256sum`,
`shasum -a 256`, `sha256` or `Get-FileHash`), install to `~/.local/bin` or
`%LOCALAPPDATA%\Programs\emuster`, print a PATH hint, and offer to run `emuster setup`.
With `--from-source DIR` and `go` on PATH they build instead.

## Orchestrator protocol (docs/orchestrators.md)

1. `emuster list --json` to see who is available.
2. Write a self-contained brief per subtask (role, files allowed, checks to run,
   "do not commit").
3. `emuster run --auto --kind agent --cap code --repo . --brief b.md --json`
   (parallel jobs only on disjoint files). Agent CLIs do these jobs, and API providers
   that list `code`.
4. Review `emuster diff JOB`; run the project's checks in the job workspace.
5. `emuster take JOB`; on rejection send a correction brief as a new job.
Paid providers need the user's approval; providers whose `data_policy` is `trains` are used
unless the user objects (`--allow-training=false`). Large requests can use three levels:
solver, orchestrators (agent CLIs) and workers (API providers in nested jobs).
