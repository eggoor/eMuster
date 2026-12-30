# Adding providers

Providers are described in `<user config>/providers.json` (`emuster setup` writes a
built-in catalog there: the known agent CLIs plus free API providers generated from
awesome-free-ai; `emuster paths` shows the location) or in the host
`<host config>/providers.json`. Both are optional. User entries replace host entries
with the same `id` completely; `{"id": "x", "remove": true}` in the user file removes
the host entry.

A provider file has this shape:

```json
{
  "schema": 1,
  "providers": [ ... ],
  "secrets": { ... }
}
```

Unknown JSON fields are reported as warnings. Run `emuster list` and `emuster check` after
editing. `emuster setup` already writes these agent templates as part of its built-in catalog;
the templates below match it and can be copied or adapted.

## Agent CLI providers

Agent providers run an argv array (no shell) in the job workspace. `command` is
required. Placeholders available in `command` elements and `env` values: `{model}`,
`{prompt}`, `{prompt_file}`, `{workdir}`. Set `"stdin": "prompt"` to send the brief on
standard input. `requires` defaults to `[command[0]]`. `env` values of the form
`secret:<name>` are resolved from the secret store; anything else is literal.

### OpenCode

```json
{
  "id": "opencode-iceman",
  "kind": "agent",
  "description": "OpenCode with the Iceman free model",
  "capabilities": ["code", "review", "docs", "text"],
  "strength": 4,
  "order": 10,
  "cost": "free",
  "data_policy": "unknown",
  "command": ["opencode", "run", "--standalone", "--auto", "-m", "{model}", "-"],
  "stdin": "prompt",
  "model": "opencode/iceman-free"
}
```

Log in with `opencode auth login` or pass an API key via `env`, for example
`"env": {"OPENROUTER_API_KEY": "secret:openrouter"}` after
`emuster secret set openrouter`.

### Codex CLI

```json
{
  "id": "codex",
  "kind": "agent",
  "description": "OpenAI Codex CLI",
  "capabilities": ["code", "review", "docs", "text"],
  "strength": 5,
  "order": 20,
  "cost": "free",
  "data_policy": "trains",
  "command": ["codex", "exec", "--skip-git-repo-check", "-s", "workspace-write", "-m", "{model}", "-"],
  "stdin": "prompt",
  "model": "gpt-6-luna"
}
```

Codex login is `codex login`. It comes with some free use, so `cost` is `free`; with a paid
plan, set it to `paid` to have automatic selection wait for `--allow-paid`. `data_policy` is
`trains` because, with a personal ChatGPT plan, OpenAI may train on what Codex processes
unless you turn that off in the data controls of your account.

Codex runs commands in a sandbox that has no network access and may write only in the
workspace. That is enough for a coding job, but an emuster that Codex starts cannot reach
any provider, so do not give Codex a part to lead (see
[Three levels](orchestrators.md#three-levels)). Its documentation names the setting that
opens the network, `-c sandbox_workspace_write.network_access=true`, and `--add-dir` adds
a writable folder, here eMuster's state folder. Both apply to every command Codex runs, so
put them in a provider entry of its own. eMuster has not been tested that way.

### Gemini CLI

```json
{
  "id": "gemini-cli",
  "kind": "agent",
  "description": "Google Gemini CLI",
  "capabilities": ["code", "review", "docs", "text"],
  "strength": 3,
  "order": 40,
  "cost": "free",
  "data_policy": "trains",
  "command": ["gemini", "--yolo", "--skip-trust", "-m", "{model}", "-p", "{prompt}"],
  "model": "gemini-3.8-flash",
  "env": {"GEMINI_API_KEY": "secret:gemini"}
}
```

Store the key with `emuster secret set gemini`; until then eMuster passes the provider
over. To use Gemini CLI's interactive login instead, remove the `env` line from the
provider in your `providers.json`. The free tier may use content to improve Google
products, so `data_policy` is `trains`; `--allow-training=false` leaves it out.

### GitHub Copilot CLI

```json
{
  "id": "copilot",
  "kind": "agent",
  "description": "GitHub Copilot CLI",
  "capabilities": ["code", "review", "docs", "text"],
  "strength": 4,
  "order": 30,
  "cost": "free",
  "data_policy": "trains",
  "command": ["copilot", "--allow-all-tools", "-p", "{prompt}"]
}
```

Log in by running `copilot` and then `/login`. GitHub Copilot comes with some free use, so
`cost` is `free`; with a paid plan, set it to `paid` to have automatic selection wait for
`--allow-paid`. `data_policy` is `trains` because, with the Free, Pro and Pro+ plans,
GitHub [trains on interaction data](https://github.blog/news-insights/company-news/updates-to-github-copilot-interaction-data-usage-policy/)
unless you turn that off in the Copilot settings of your account. It does not run on Intel Macs: its darwin-x64 binary, shipped by both npm and Homebrew, crashes at
start (seen with 1.0.129), so `emuster setup` does not offer to install it there.

### Google Antigravity CLI

```json
{
  "id": "agy",
  "kind": "agent",
  "description": "Google Antigravity CLI",
  "capabilities": ["code", "review", "docs", "text"],
  "strength": 3,
  "order": 50,
  "cost": "free",
  "data_policy": "trains",
  "command": ["agy", "--dangerously-skip-permissions", "-p", "{prompt}"]
}
```

Homebrew's suggested replacement for its disabled `gemini-cli` formula; a different CLI
from Gemini CLI. Install it on macOS with `brew install --cask antigravity-cli`; on Linux
and Windows use the official installer from the
[Antigravity CLI docs](https://www.antigravity.google/docs/cli-overview). Log in with
`agy login`. For individual accounts, free and paid, Google uses prompts, code context
and responses to improve its products and models while Enable Telemetry is on (the
default; see the [Antigravity terms](https://antigravity.google/terms)), so
`data_policy` is `trains`; `--allow-training=false` leaves it out. Without `--model` it uses
the CLI's default model; add `"--model", "{model}"` and a `model` to pick one (`agy models`
lists them).

### Claude Code

```json
{
  "id": "claude",
  "kind": "agent",
  "description": "Anthropic Claude Code CLI",
  "capabilities": ["code", "review", "docs", "text"],
  "strength": 5,
  "order": 60,
  "cost": "paid",
  "data_policy": "unknown",
  "command": ["claude", "--dangerously-skip-permissions", "-p"],
  "stdin": "prompt",
  "limit_patterns": [
    "hit your .{0,40}(limit|budget)",
    "spend limit reached",
    "credit balance is too low",
    "usage credits ran out",
    "out of usage credits",
    "temporarily limiting requests",
    "request rejected \\(429\\)"
  ],
  "login_patterns": ["login expired"]
}
```

Log in with `claude auth login` (or set `ANTHROPIC_API_KEY`). Because `cost` is `paid`,
automatic selection needs the user's approval (`--allow-paid`). Add `"--model", "{model}"`
and a `model` to pick a specific model. The patterns cover
[messages](https://code.claude.com/docs/en/errors) that the built-in ones miss, such as
"You've hit your session limit", so that a run goes on to the next provider.

### Grok Build

```json
{
  "id": "grok",
  "kind": "agent",
  "description": "xAI Grok Build CLI",
  "capabilities": ["code", "review", "docs", "text"],
  "strength": 4,
  "order": 70,
  "cost": "paid",
  "data_policy": "unknown",
  "command": ["grok", "--always-approve", "--prompt-file", "{prompt_file}"]
}
```

Log in with `grok login` (use `grok login --device-auth` over SSH, or set `XAI_API_KEY`).
Because `cost` is `paid`, automatic selection needs the user's approval (`--allow-paid`).
Without `--model` it uses the CLI's default model; add `"--model", "{model}"` and a `model`
to pick one (`grok models` lists them). npm and WinGet install Grok 1.x, for which this
command is meant. The native installer in the xAI docs installs 2.x, where `--prompt-file`
is not confirmed; if `grok --help` does not list it, use `"-p", "{prompt}"` instead.

## API providers

API providers speak the OpenAI-compatible `/chat/completions` protocol (with SSE
streaming and `/models` for checks). Required fields are `api.base_url` and
`api.model`; `api.secret` is optional and, when absent, no `Authorization` header is
sent. Other fields: `api.max_output_tokens` (default 8192), `api.temperature`, and
`api.system` (system prompt). Default timeout is 15m.

Store the secret by name, for example `emuster secret set openrouter`, then reference
that name in `api.secret`. `emuster secret where openrouter` shows where it is stored
without revealing the value. Secrets are never put in `providers.json`. A provider
whose secret cannot be found shows `missing secret <name>` in `emuster list` and is
skipped by `emuster run`, so unused entries never stop a job.

`api.model` may be `"auto"` when you do not know a model id: eMuster lists the
provider's models, picks a chat model (a router id such as `openrouter/free` first,
then ids marked free, never embedding, audio, image or similar models) and remembers
the pick for 24 hours. The pick is a heuristic; `emuster check <id>` shows it, and you
can replace `"auto"` with any id from the provider's model list.

### Letting an API provider change files

API providers do text jobs. They can also do agent jobs, in which eMuster itself acts as
the agent: it sends the model the brief and the files it asks for, makes its edits in the
job's copy of the repository and returns its report. Name the provider to try it:

```sh
emuster run --provider groq --repo . --brief task.md
```

`--auto` chooses it for such jobs if its capabilities include `code`:

```json
"capabilities": ["code", "review", "text"]
```

All API providers of the built-in catalog have `code`, though most have not been tried on
such jobs yet. The provider receives files of your repository, so check its `data_policy`
and terms, and remove `code` where you do not want that or where the results are poor;
`emuster setup` does not put it back. Also:

- Choose a capable model by its id. `auto` takes the first free model by name, whatever it
  is good at, and a router such as `openrouter/free` may answer every request of a job
  with another model.
- A small job takes 1 to 5 requests, and none takes more than 20. eMuster waits up to 2
  minutes for a per-minute quota; at a longer limit the next API provider goes on with the
  job. A quota of a few thousand tokens per minute only carries small jobs.
- Providers from the built-in catalog have `order` 200 and above, so agent CLIs come first.
  Lower the number to prefer an API provider, or pass `--by api` to use no agent CLI.
- Reasoning counts as output. If answers are cut off, raise `api.max_output_tokens`, to
  24000 for example, and lower it if the provider refuses the default of 8192.
- The model cannot run commands, so run the project's checks before `emuster take`.

### OpenRouter (OpenAI-compatible)

```json
{
  "id": "openrouter-flint",
  "kind": "api",
  "description": "OpenRouter free model",
  "capabilities": ["code", "review", "text"],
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
```

```sh
emuster secret set openrouter
```

### Google Gemini (OpenAI-compatible endpoint)

```json
{
  "id": "gemini-api",
  "kind": "api",
  "description": "Google Gemini via OpenAI-compatible API",
  "capabilities": ["text", "long-context"],
  "strength": 3,
  "order": 50,
  "cost": "paid",
  "data_policy": "trains",
  "api": {
    "base_url": "https://generativelanguage.googleapis.com/v1beta/openai",
    "model": "gemini-3.8-flash",
    "secret": "gemini"
  },
  "timeout": "15m"
}
```

```sh
emuster secret set gemini
```

Replace the model id with one available to your key. Set `data_policy` accurately
(`--allow-training=false` leaves out providers with `trains`) and `cost` to match your
billing.

### Local llama.cpp / LM Studio

```json
{
  "id": "local-llama",
  "kind": "api",
  "description": "Local OpenAI-compatible server (llama.cpp or LM Studio)",
  "capabilities": ["text"],
  "strength": 2,
  "order": 90,
  "cost": "free",
  "data_policy": "no-training",
  "api": {
    "base_url": "http://localhost:8080/v1",
    "model": "local-model"
  },
  "timeout": "15m"
}
```

Omit `api.secret`: no `Authorization` header is sent when it is absent, which is
usually what local servers expect. Adjust `base_url` (for example to the port your
server listens on) and set `model` to the model id the server exposes; `emuster check
local-llama` verifies that `GET /models` lists it.

## Common provider fields and secret overrides

- `id`: `^[a-z0-9][a-z0-9._-]{0,63}$`, unique.
- `capabilities`: free-form lowercase tags; well-known: `code`, `review`, `docs`,
  `text`, `long-context`.
- `strength`: 1..5 (default 3); `order`: lower is preferred (default 100).
- `cost`: `free` or `paid` (default `paid`).
- `data_policy`: `no-training`, `may-log`, `trains`, `unknown` (default `unknown`).
- `timeout`: Go duration (default 45m agents, 15m APIs).
- `limit_patterns`, `login_patterns`: extra case-insensitive Go regexps used to detect
  rate limits or login failures in provider output / errors.
- `max_prompt_bytes`: agent prompt limit before failing unless `{prompt_file}` or
  `stdin` is used (default 100000).

Secret overrides in the top-level `secrets` map control where a named secret is read:

```json
"secrets": {
  "openrouter": {"env": "OPENROUTER_API_KEY"},
  "zai": {"keychain_service": "opencode-zai"}
}
```

Available keys are `env` (read an existing environment variable first),
`keychain_service` (macOS Keychain), `service` (Linux/BSD `secret-tool`), and `target`
(Windows Credential Manager). `EMUSTER_SECRET_<NAME>` (upper-cased, `.`/`-` to `_`) is
always checked before the OS store.

### Exporting and importing secrets

`emuster secret export` and `emuster secret import` move stored values in an encrypted
versioned bundle (`emuster-secret-bundle` v1, PBKDF2-HMAC-SHA256 + AES-256-GCM; no
plaintext mode). The passphrase is read without echo (anything but empty is accepted) or from
a 0600 file with `--passphrase-file PATH`, never from argv or the environment.
`export --all` covers every referenced secret (`api.secret`, top-level `secrets` keys
and agent `env` `secret:<name>` values), including environment overrides, and reports
each source via `Where` without values. `import --file PATH` decrypts and validates
the whole bundle before writing; it skips existing names unless `--overwrite` is
given, writes through the same store chain (`Set`, including these overrides, never
environment variables), and reports names shadowed by the environment. (Import also
keeps its existing `--from-env` and `--dotenv PATH` sources.) Export files remain
sensitive encrypted data. `providers.json`, agent CLI logins/OAuth and state are not
included.
