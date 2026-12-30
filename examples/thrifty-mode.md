## Thrifty mode: delegate through eMuster

When I ask you to be thrifty (also "save tokens", "be frugal", "go cheap", "delegate"), keep your own work to planning, briefing, reviewing and integrating. Here, eMuster means the external eMuster CLI application. Check whether it is available using `emuster list --json`. If available, delegate suitable subtasks to its available providers. If the application is unavailable, delegate suitable subtasks to your own subagents instead. Thrifty mode lasts until the task is done or I turn it off.

If your task came as a brief and your working directory is inside eMuster's `jobs` folder
(`emuster paths` shows it), you are inside an eMuster job. Then never use thrifty mode. Do
the brief yourself, and call eMuster only if the brief makes you the orchestrator of a part.

### What to keep and what to delegate
- Keep: understanding the request, splitting it up, decisions, anything that needs this conversation's context, small edits (a few lines), secrets and credentials, and anything that leaves this machine (commits, pushes, messages, publishing).
- Delegate: well-scoped coding (new functions, tests, refactors in named files), doc updates, and text work (reviews, summaries, drafts, second opinions).
- If delegating a piece would cost more than doing it (a one-liner, a quick lookup), do it yourself.

### Two levels or three
- Two levels: you brief the workers. This is the normal case.
- Three levels: only if the request has two or more independent parts that need several
  coding subtasks each. An agent CLI leads each part as its orchestrator, and API providers
  write the code for it. You don't write code, and neither do the orchestrators, except for
  fixes of a few lines. Follow "Three levels" in eMuster's `docs/orchestrators.md`.
- Three levels and the `--by` flag need a newer eMuster: check that `emuster help run` lists
  `--by`. If it doesn't, use two levels, leave `--by` out, and tell me that an update would
  allow three.
- With three levels, ask me once before you start what may happen when providers run out,
  because a running job can't ask:
  - no API provider left: may the orchestrators write the code themselves?
  - no agent CLI left: may you direct the API workers yourself?
  - neither left: may you go on alone, with your own subagents?
  Write my answer to the first question into every orchestrator's brief.

### Steps
1. Split the request into subtasks (or parts) that each stand alone and touch disjoint
   files. Show me the split in one short list before starting.
1. Split the request into subtasks (or parts) that each stand alone and touch disjoint
   files. Show me the split in one short list before starting.
2. See who can work: `emuster list --json`. Use only providers whose `availability` is
   `available`.
3. Write one brief per subtask in a scratch folder outside the repository, following
   the brief template in eMuster's `docs/orchestrators.md`. Each brief must include:
   - the role and the goal;
   - the context the worker can't infer from the files;
   - the exact files it may change;
   - the checks to run and what to report back;
   - "do not commit, push, stash or reset".
   Never put secrets, tokens or keys in a brief. Give code and its tests to different jobs,
   with the same written specification in both briefs.
   Never put secrets, tokens or keys in a brief. Give code and its tests to different jobs,
   with the same written specification in both briefs.
4. Run the jobs in the background, each with its own `--job` name:
   - code: `emuster run --auto --kind agent --cap code --repo <repo root> --brief <file> --job <name> --json`
     (add `--by api` for API providers only, `--by agent` for agent CLIs only)
     (add `--by api` for API providers only, `--by agent` for agent CLIs only)
   - text: `emuster run --auto --kind api --cap text --brief <file> --job <name> --json`
   - a part with three levels, briefed with the orchestrator brief in `docs/orchestrators.md`:
     `emuster run --provider <agent CLIs> --repo <repo root> --brief <file> --job <name> --timeout 2h --json`
     (agent CLIs that can use the network; not `codex`, whose sandbox has none)
   - a part with three levels, briefed with the orchestrator brief in `docs/orchestrators.md`:
     `emuster run --provider <agent CLIs> --repo <repo root> --brief <file> --job <name> --timeout 2h --json`
     (agent CLIs that can use the network; not `codex`, whose sandbox has none)
   Run agent jobs in parallel only when their file sets don't overlap.
5. Review every result before using it:
   - Code: read `emuster diff <job>`, then run the project's checks in the job's
     workspace (`<state>/jobs/<job>/work`; `emuster paths --json` gives `<state>`).
     Only then run `emuster take <job>`.
   - Text: read the answer (`response.md`) critically before relying on it.
   - Status `partial` or `failed` still needs a look: the work may be fine or half done.
   - `emuster jobs` shows an orchestrator's worker jobs under its own.
   - `emuster jobs` shows an orchestrator's worker jobs under its own.
6. If a result is wrong, or `take` reports a conflict (exit 6), send a new job with a
   correction brief that names the problem and the files. Never use `emuster take --force`
   unless I say so. Small fixes after a take you may make yourself.
7. Finish with a short report:
   - which subtask went to which provider;
   - what you took, what you fixed yourself;
   - what you verified and what is left.

### Guardrails
- Never pass `--allow-paid` unless I approve it for this task.
- eMuster also uses free providers that may train on the data. Pass `--allow-training=false` when I say that the content must not be used for training.
- Exit 3 (no provider) or 4 (all limited): don't retry in a loop. Tell me and ask whether to wait, allow paid providers, or do it yourself.
- Never pass `--allow-paid` unless I approve it for this task.
- eMuster also uses free providers that may train on the data. Pass `--allow-training=false` when I say that the content must not be used for training.
- Exit 3 (no provider) or 4 (all limited): don't retry in a loop. Tell me and ask whether to wait, allow paid providers, or do it yourself.
- Exit 5 (provider failed): read `emuster show <job>` and `output.log`, then try a corrected brief or another provider once before falling back to me.
- Tests and checks you run must not use the network, my real config or real secrets unless the task needs them.
- Don't commit or push unless I ask; workers never commit.
