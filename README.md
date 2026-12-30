# eMuster

eMuster (eggor's Muster) is a host/user-level pool of AI providers — agent CLIs (such as
OpenCode, Codex, Gemini CLI, Copilot CLI, Antigravity CLI, Claude Code and Grok Build)
and plain OpenAI-compatible HTTP APIs — that any orchestrating agent or human can delegate
subtasks to. It gathers the providers available to a user on a host, reports which of them
can be used right now, and runs a job on one of them.

Nothing host-specific lives in a project repository: the provider catalog, secrets and
rate-limit state belong to the host and the user. eMuster is one self-contained Go
executable (standard library only, `CGO_ENABLED=0`) for Windows, macOS, Linux and
FreeBSD. Every command has human-readable output and `--json` output for agents, and
eMuster never prints, logs or writes secret values.

## Install

### macOS, Linux and FreeBSD (`install.sh`)

```sh
sh scripts/install.sh
```

The script downloads `emuster_<os>_<arch>` and `SHA256SUMS` from the GitHub release,
verifies the SHA-256 checksum, installs to `~/.local/bin` (or `$EMUSTER_INSTALL_DIR`),
prints a PATH hint if needed, and offers to run `emuster setup` (default No). It never
uses `sudo`.

Options:

- `--from-source DIR` — build from a source checkout in `DIR` with `CGO_ENABLED=0`
  instead of downloading (requires `go` on PATH).
- `--no-setup` — do not offer to run `emuster setup`.
- `--insecure-skip-verify` — skip checksum verification (not recommended).
- `-h`, `--help` — show usage.

Environment variables: `EMUSTER_INSTALL_DIR` (default `~/.local/bin`) and
`EMUSTER_DOWNLOAD_BASE` (default
`https://github.com/eggoor/eMuster/releases/latest/download`). On Windows shells such as
MINGW/MSYS/CYGWIN the script tells you to use `install.ps1`.

### Windows (`install.ps1`, PowerShell 5.1)

```powershell
powershell -ExecutionPolicy Bypass -File scripts\install.ps1
```

The script downloads and verifies `emuster_windows_<arch>.exe`, installs it to
`%LOCALAPPDATA%\Programs\emuster\emuster.exe` (or `$env:EMUSTER_INSTALL_DIR`), asks before
adding the directory to your user PATH, and asks whether to run `emuster setup`.
Parameters: `-FromSource <dir>`, `-NoSetup`, `-InsecureSkipVerify`, `-DownloadBase`.
It never requests elevation.

### From source

With Go 1.27 or newer:

```sh
CGO_ENABLED=0 go build -o emuster ./cmd/emuster
```

### Upgrading from muster

eMuster was called muster, and its command was `muster`. Install eMuster as above and use
`emuster` instead. Nothing has to be moved or entered again:

- A config or state directory named `muster` is used until one named `emuster` exists in
  the same place.
- The variables `MUSTER_CONFIG_DIR`, `MUSTER_STATE_DIR`, `MUSTER_HOST_CONFIG_DIR` and
  `MUSTER_SECRET_<NAME>` work when their `EMUSTER_` versions are not set.
- Secrets stored as `muster:<name>` are found, and `emuster secret import --file` reads
  bundles that muster wrote. New secrets and bundles get the new name, so muster cannot
  read those.

The installers read only the `EMUSTER_` variables and leave the old `muster` executable in
place. Delete it, and on Windows its PATH entry, when you no longer need it.

Or `sh scripts/install.sh --from-source .` / `.\scripts\install.ps1 -FromSource .`.

## Quick start

`emuster help` (or just `emuster`) describes eMuster and its commands; `emuster help
COMMAND` or `emuster COMMAND --help` lists a command's flags.

1. `emuster setup` — write the built-in catalog to your user `providers.json` (the known
   agent CLIs plus free API providers, see [Configuration](#configuration)), then
   detect installed agent CLIs and package managers, offer install recipes (asking
   `Install? [y/N]`, default No) and each new CLI's login command. At the end it tests
   every provider that is set up, like `emuster check --deep` (`--no-check` leaves that
   out). Commands that find no `providers.json` offer to run setup. If `providers.json`
   already exists, setup asks whether to **merge** the built-in catalog into it (add
   the providers it lacks, update defaults you have not changed, keep everything else;
   the default), **overwrite** it (the old file is kept as `providers.json.bak-<time>`) or **skip** it (leave it as it is);
   `--merge`, `--overwrite` or `--skip-config` answers in advance, `--dry-run` only
   reports what it would do.
2. Edit your `providers.json` to match the providers you have (see
   [Configuration](#configuration)). `emuster paths` prints the exact locations.
3. Store an API key if a provider needs one: `emuster secret set openrouter`
   (the value is read without echo). `emuster secret where openrouter` shows where it
   was found, never the value. To move stored keys between machines,
   `emuster secret export --all FILE` writes an encrypted bundle (passphrase prompted,
   any non-empty one) and `emuster secret import --file FILE` restores it; see
   [Secrets](#secrets).
4. `emuster list` — see configured providers with kind, capabilities, cost, data policy
   and availability.
5. `emuster check [--deep] [--verbose] [ids...]` — check that agent requirements are on PATH (and
   optional `version_command`), that API secrets exist and `GET /models` lists the
   model, or with `--deep` send a one-line chat request (for agents: a tiny test job).
   Without ids, `--deep` tests every agent and API provider that is set up, paid ones
   too, four at a time and each for at most 3 minutes. A provider that passes shows
   `ready to serve` after a deep check. A quick check says `set up` and how the last deep check ended, for example
   `set up, test passed 5m ago` or `set up, not tested (--deep tests it)`, or `disabled
   until <t>: <reason>` when runs pass the provider over; add
   `--verbose` to see what was checked. Any other line shows the problem: `missing`
   (program not on PATH), `missing-secret` (key not stored), `error`, `limited` or
   `login`, with details. In `--json` the result is `ok` for a pass, with `tested`
   true after a deep check. The exit code is 1 if any verdict is not `ok`, except that
   `missing-secret` counts only for providers you name, so keys you never stored do
   not fail a plain `emuster check`.
6. `emuster run --auto --repo . --brief brief.md` (or
   `emuster run --provider opencode-iceman --brief brief.md --repo .`) — run an agent job on an
   isolated copy of the repository. API providers can do such jobs too (see
   [docs/providers.md](docs/providers.md#letting-an-api-provider-change-files)).
   For a text answer use `emuster run --auto --kind api --brief brief.md`; it is written to
   `<job>/response.md` and printed. The job id and outcome are printed.
7. `emuster diff JOB` — review the changes in the job.
8. `emuster take JOB` — apply the job's changes to the source directory. Conflicts are
   refused (`--force` overrides) with exit code 6; on rejection, send a correction
   brief as a new job.

Other job commands: `emuster jobs` (jobs started from inside another job are listed under
it), `emuster show JOB`,
`emuster clean [JOB | --older-than D]` (with no arguments it removes only finished jobs:
taken ones, API jobs, and agent jobs that left no changes; it keeps and lists running
jobs and changes not yet taken). Global flags (before or after the command):
`--json`, `--config-dir DIR`, `--state-dir DIR`. Exit codes: 0 ok, 2 usage,
3 no provider available, 4 all candidates limited, 5 provider failed, 6 conflict on
take, 1 other error.

For orchestrating agents, see [docs/orchestrators.md](docs/orchestrators.md). For
adding providers, see [docs/providers.md](docs/providers.md).

### Thrifty mode for your main agent

[examples/thrifty-mode.md](examples/thrifty-mode.md) is a ready-made instruction block
for the expensive agent you talk to. When you ask it to be thrifty, it splits your
request into small subtasks, hands them to free providers through eMuster, and keeps
planning, review and integration for itself. For a large request it can work on three
levels: agent CLIs each lead one part, and API providers write the code for them (see
[Three levels](docs/orchestrators.md#three-levels)). It keeps eMuster's guardrails: no
paid providers without your approval, every result reviewed before `emuster take`, no
commits.

Add the file's contents to the instructions your agent loads in every session, for
example:

| Agent | Global instructions file |
|---|---|
| Claude Code | `~/.claude/CLAUDE.md` |
| Codex CLI | `~/.codex/AGENTS.md` |
| Gemini CLI | `~/.gemini/GEMINI.md` |
| OpenCode | `~/.config/opencode/AGENTS.md` (it also reads `~/.claude/CLAUDE.md` unless `OPENCODE_DISABLE_CLAUDE_CODE` is set) |

or to a project's `AGENTS.md` / `CLAUDE.md` to enable it for one repository only. Then
say "be thrifty" (or "save tokens", "delegate") in a request. The agent needs a shell
on the machine where eMuster is installed. Agents eMuster runs as workers may read the
same global file (OpenCode reads `~/.claude/CLAUDE.md`), so the example tells them
not to delegate from inside an eMuster job unless their brief makes them lead a part.

## Configuration

Providers are configured in `<host config>/providers.json` and
`<user config>/providers.json`. Both are optional. Entries are merged by `id`: a user
entry replaces the host entry with the same id completely, and a user entry
`{"id": "x", "remove": true}` removes host entry `x`. `secrets` maps are merged by key,
user over host. Unknown JSON fields produce a warning, not an error.

`emuster setup` writes a built-in catalog to your user `providers.json`:

- the agent CLIs eMuster knows (`opencode-iceman`, `codex`, `gemini-cli`, `copilot`, `agy`,
  `claude`, `grok`);
- about 60 OpenAI-compatible API providers generated from the
  [awesome-free-ai](https://github.com/KhairallahA/awesome-free-ai) list of free AI services,
  plus a few eMuster adds itself (OrcaRouter). The awesome-free-ai data is MIT-licensed;
  see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
  Each uses a secret named after its id (store the key with `emuster secret set <id>`),
  except the few that need no key at all; providers whose key is missing show
  `missing secret <id>` in `emuster list` and are skipped by `emuster run`. One-time trial
  credits are marked `paid`; offers whose terms say prompts are used for training are
  marked `trains`. Where awesome-free-ai names no model, `api.model` is `"auto"`.

A generated entry looks like this:

```json
{
  "id": "groq",
  "kind": "api",
  "description": "Groq: Free plan with per-model limits, e.g. openai/gpt-oss-120b: 10 RPM, 100 RPD, 8K TPM, 200K TPD",
  "capabilities": ["code", "review", "text"],
  "order": 200,
  "cost": "free",
  "data_policy": "unknown",
  "api": {"base_url": "https://api.groq.com/openai/v1", "model": "openai/gpt-oss-120b", "secret": "groq"}
}
```

Edit the file freely afterwards. A later `emuster setup` asks before it changes the file:
a merge adds the built-in providers whose id the file lacks (to keep one out, leave
`{"id": "x", "remove": true}` in its place) and updates entries that still have a built-in
default which changed since: `capabilities` of API providers, `cost` and `data_policy` of
`codex` and `copilot`. What you changed, unknown fields and `secrets` stay as they are. An
overwrite saves the old file next to it first.

### Provider fields

- `id`: `^[a-z0-9][a-z0-9._-]{0,63}$`, unique.
- `kind`: `agent` (a CLI that edits files in a workspace) or `api` (a chat model behind an
  HTTP API).
- `description`: free text shown in listings.
- `capabilities`: free-form lowercase tags; well-known ones are `code`, `review`,
  `docs`, `text`, `long-context`. `code` on an API provider lets `--auto` give it jobs
  that change files, which sends it files of the repository. All built-in API providers
  have it; remove it from those that must not get your code or do such jobs badly.
- `strength`: 1..5 (default 3); `order`: integer, lower is preferred (default 100).
- `cost`: `free` or `paid` (default `paid`). `data_policy`: `no-training`, `may-log`,
  `trains` or `unknown` (default `unknown`). See [Limits, costs and
  state](#limits-costs-and-state) for what they do.
- `timeout`: Go duration; default `45m` for agents (one job), `15m` for APIs (one request).
- `limit_patterns`, `login_patterns`: case-insensitive Go regular expressions added to
  the built-in rate-limit and login patterns.

Agent providers:

- `command`: argv array (required). No shell is involved, so the same catalog works on
  Windows and Unix.
- `stdin`: set to `"prompt"` to pass the prompt on standard input instead of an
  argument.
- `requires`: executables that must be on PATH; default `[command[0]]`.
- `model`: model name substituted into placeholders.
- `version_command`: optional argv array used by `emuster check`.
- Placeholders in `command` elements and `env` values: `{model}`, `{prompt}` (the brief
  text), `{prompt_file}` (absolute path of the brief file), `{workdir}`.
- `max_prompt_bytes` (default 100000): when the prompt exceeds this, or on Windows
  when the command line would exceed 30000 characters, the run fails with a clear error
  unless the command uses `{prompt_file}` or `stdin`.
- `env`: environment variables added for the provider process. A value
  `secret:<name>` is resolved through the secret store; anything else is literal.

API providers:

- `api.base_url`, `api.model`: required. `api.model` may be `"auto"`: eMuster then lists
  the provider's models (`GET /models`), picks a chat model (a router such as
  `openrouter/free` first, then ids marked free, skipping embedding, audio, image and
  similar models), remembers the pick in its state for 24 hours, and picks again
  after a 404 or model error. `emuster check` always re-picks and shows the choice.
- `api.secret`: optional secret name; no `Authorization` header is sent when absent.
- `api.max_output_tokens`: default 8192; `api.temperature`: optional;
  `api.system`: optional system prompt.

`secrets.<name>` maps optional per-secret overrides for where to find/store a secret:
`env` (an existing environment variable name to read first, e.g. `OPENROUTER_API_KEY`),
`keychain_service` (macOS), `service` (secret-tool), `target` (Windows Credential
Manager).

## Where files live

| | Unix-like (incl. macOS) | Windows |
|---|---|---|
| host config | `/etc/emuster` | `%ProgramData%\emuster` |
| user config | `$EMUSTER_CONFIG_DIR`, else `$XDG_CONFIG_HOME/emuster`, else `~/.config/emuster` | `$EMUSTER_CONFIG_DIR`, else `%APPDATA%\emuster` |
| state | `$EMUSTER_STATE_DIR`, else `$XDG_STATE_HOME/emuster`, else `~/.local/state/emuster` | `$EMUSTER_STATE_DIR`, else `%LOCALAPPDATA%\emuster\state` |

`EMUSTER_HOST_CONFIG_DIR` overrides the host config directory. `emuster paths` prints
the resolved directories (and `emuster paths --json` prints them as JSON).

Under the state directory:

- `state.json` — per-provider runtime state: `disabled_till`, `reason`, `runs`,
  `successes`, `failures`, `last_used`, and the result of the last deep check
  (`last_test`, `last_test_at`). A missing file means empty state.
- `state.lock` — serializes updates.
- `jobs/<job-id>/` — one directory per job containing `job.json`, `brief.md`,
  `output.log`, `work/` (the isolated copy) and, for API providers, `response.md`.
- `installed.json` — what `emuster setup` installed.
- User secrets file fallback: `<user config>/secrets/<name>`.

## Secrets

Secrets are referenced by name (in `api.secret` or as `secret:<name>` in `env`) and are
never stored in `providers.json`, never printed, logged, passed in argv or included in
errors. `emuster secret set NAME` reads the value without echo. Resolution order:

1. `secrets.<name>.env` if configured, then `EMUSTER_SECRET_<NAME>` (upper-cased; `.`
   and `-` become `_`).
2. The OS store:
   - **macOS**: the login Keychain via `security` (`keychain_service` or `<name>`).
   - **Linux/BSD**: `secret-tool` when it is on PATH (`service` or `emuster:<name>`).
   - **Windows**: Credential Manager generic credential with target `target` or
     `emuster:<name>`.
3. A file `<user config>/secrets/<name>` (trailing newline trimmed). On Unix it is
   refused unless its permissions are 0600 or stricter.

`emuster secret where NAME` reports where a secret was found without revealing its value.

### Exporting and importing secrets

`emuster secret export [--all] [--force] [--dry-run] [--passphrase-file PATH] FILE [NAME...]`
writes an encrypted bundle of the named secrets or, with `--all`, every known secret
(`api.secret`, top-level `secrets` keys and agent `env` `secret:<name>` values),
resolving overrides and environment variables and reporting each source without
printing values. Explicit missing names fail; `--all` reports them and exports the
rest.

`emuster secret import (--from-env | --dotenv PATH | --file PATH) [--dry-run] [--overwrite] [--passphrase-file PATH]`
imports from exactly one source; `--from-env` and `--dotenv` work as before, and
`--overwrite` is only valid with `--file`. Import from a bundle skips existing names
unless `--overwrite` is given, writes through the normal store (OS keychain or
fallback file, respecting `secrets` overrides), never the environment, reports names
shadowed by environment variables, and verifies nothing over the network. It
decrypts and validates the whole bundle before any write; `--dry-run` only reports
what it would do. OS stores are not transactional, so a mid-way backend failure can
leave earlier entries stored; rerunning the import is safe.

Bundles are versioned JSON envelopes (`emuster-secret-bundle` v1) encrypted with
AES-256-GCM under a PBKDF2-HMAC-SHA256 key (600000 iterations, random salt);
authenticated envelope metadata holds no names, host or time. Limits: 16 MiB file,
8 MiB plaintext, 4096 entries, 1 MiB per value, 100000..5000000 iterations. A wrong
passphrase or tampering gives one generic error.

Passphrases are read without echo, may be anything but empty and are confirmed
on export; they are never accepted in argv or the environment. Non-interactive use requires
`--passphrase-file PATH` (`-` reads stdin), and on Unix that file must be 0600 or
stricter. There is no plaintext export mode. Export refuses to overwrite `FILE`
without `--force`, writes atomically (0600 on Unix; on Windows it relies on the
user-directory ACL), and does not support `-` as the destination. Export files remain
sensitive encrypted data. `providers.json`, agent CLI logins/OAuth and state are not
included in a bundle.

## Limits, costs and state

eMuster classifies provider failures from the tail of the output and from HTTP
responses: login failures (HTTP 401, auth wording, `login_patterns`), then rate limits
and quotas (HTTP 429/402, phrases like `rate limit`, `quota`, `overloaded`, plus
`limit_patterns`). Reset times are taken from `Retry-After`, `x-ratelimit-reset*`
headers or text such as `try again in 30 minutes` / `reset at <time>`.

When a provider hits a limit or login failure, `emuster run` records `disabled_till` in
`state.json` (the reset time when known, otherwise now + 3 hours for a limit or + 24
hours for a login) and tries the next candidate. A request that is too large for a
provider also goes to the next one, and pauses the first for a minute. Other failures stop
and are reported.
`emuster list` shows `available`, `disabled until <t>: <reason>`, `missing <exe>` or
`missing secret <name>`. To use a disabled provider again before that time, for example
after logging in, run `emuster check --deep ID`: if it passes, the provider is enabled.
Providers marked `cost: "paid"` are only selected with `--allow-paid`. Providers whose
`data_policy` is `trains` may use your briefs and code for training; they are used unless
you pass `--allow-training=false`. `codex` and `copilot` count as `free` because they come
with some free use. If you have a paid plan there and want to be asked first, set their
`cost` to `paid` in your `providers.json`.

With `--auto`, jobs that run at the same time are spread over the providers: one that
another job is using comes after the idle ones of the same kind and cost.

## Safety notes

- `emuster setup` prints the exact install commands with their source and asks
  `Install? [y/N]` (default No). `--dry-run` only prints the plan. It runs recipes as
  argv arrays without a shell, installs at user level where possible, never adds
  `sudo`, and only shows recipes that need elevation. It never enters credentials.
- The bootstrap installers download only over HTTPS, verify SHA-256 checksums unless
  explicitly skipped, never use `sudo`, and only run `emuster setup` or modify PATH
  after asking (default No). `install.sh` only prints a PATH hint.
- Secret values never appear in the config, logs, errors or command-line arguments;
  they are referenced by name and read from the OS store, environment or a 0600 file.
- `emuster secret export` writes only an encrypted bundle (no plaintext mode) and
  prompts for a passphrase without echo; `--passphrase-file` is the only
  non-interactive option and a passphrase is never taken from argv or the
  environment. A bundle is still sensitive data. `emuster secret import` validates the
  whole bundle before writing, writes only to the secret store (never the
  environment), and skips existing names unless `--overwrite` is given.
- Agent jobs work in isolated copies under `<state>/jobs/<job-id>/work`. The source
  directory is only modified by `emuster take JOB`, which refuses to overwrite files
  that changed since the job started (or added files that already exist) unless
  `--force` is given. Review `emuster diff JOB` before taking.
- When an API provider does an agent job, the model only gets to read, search and change
  files inside that copy: links and paths that lead out of it are refused, and it cannot
  run commands. The files it reads are sent to the provider.
- Providers are started without a shell, so provider commands are portable argv arrays
  and brief content is passed as a single argument or file, not interpolated into a
  command line.

## License

Apache License 2.0. See [LICENSE](LICENSE).
