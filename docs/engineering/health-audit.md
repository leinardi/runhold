# Periodic health audit

Rerun this at the end of every milestone, before the milestone is called done.

Almost every commit in this repository was written by an agent, guarded by pre-commit hooks and a
review loop. Those guards catch what they were pointed at, and the things they were never pointed
at accumulate silently: a duplicated helper, a page that grew past reading, a suppression that
nobody would approve today, a dependency with a CVE disclosed after the last time anyone looked.
The audit exists to look at what nothing is watching, and to compare this milestone's numbers with
the last one's — a single measurement says nothing, two say which way it is going.

Three required steps. None is optional; a milestone that skips one has not been audited.

## Where the audit is written down

One committed file per milestone: **`docs/engineering/health-audits/<version>.md`**, where
`<version>` is the release tag the milestone produced (`v0.6.0`). It is not a scratch note — step 3
is a comparison, so a run whose numbers were never committed leaves the next one with nothing to
compare against, and the audit stops being a measurement.

Its shape, in this order:

1. **Header** — the version, the date, and the commit range audited.
2. **Dependency triage** — one row per finding from step 1: advisory ID, package, and the answer
   (upgraded with the commit / no fix published with the real exposure / not applicable with the
   reason). "No findings" is a legitimate table, written as such.
3. **Audit reports** — the three reports from step 2, in full. They are long; that is what makes a
   later "this was healthy three audits running" worth anything.
4. **Metrics** — the five readings from step 3, each beside the previous milestone's number.
5. **Actions** — what this audit changed or scheduled, and what was deliberately left.

---

## 1. Run `make audit-deps`, and triage what it finds

```bash
make audit-deps
```

That is cargo-deny over the Rust workspace (`make rust-deny`: the RustSec advisories, licences, bans
and sources of `deny.toml`), plus `npm audit --audit-level=high` for `web/` (with the exceptions of
`.npm-audit-exceptions` applied) and for the gitignored local `scripts/` root when it is installed.
The commit hooks run the same targets, but only when a dependency file changes, so they say nothing
about a CVE disclosed against a dependency nobody has touched. This run is the one that does.

**Every finding is triaged before the milestone closes.** Triage means one of three answers,
written into the audit file's dependency-triage table:

- upgraded, with the commit;
- no fix published, recorded with the advisory ID and what the exposure actually is;
- not applicable, with the reason — not "looks unrelated".

An advisory accepted in `.npm-audit-exceptions` (AGENTS.md, "Dependencies and dead code") passes
the web audit until its expiry, at most 92 days out, and is still triaged here: re-check whether a
fix has been published, then remove the entry, or renew it with a new date and the reason still
true. An expired entry fails `make audit-deps` and every CI run until that is done.

An advisory accepted in `deny.toml`'s `[advisories] ignore` is triaged the same way, by its ID and
its reason. One caveat that hides findings otherwise: cargo-deny leaves the workspace members'
dev-dependencies out of its graph, so an advisory against a crate only the tests, the `meta` crate
or `testenv` use is not reported; `cargo tree -e dev -i <crate>` shows whether a crate named in a
new advisory is one of them.

## 2. Re-run the three audit prompts

The assessment that produced this roadmap was three separate passes, each over a different part of
the repository, each asked to report on a fixed set of areas. They are written out below so the
next run asks the same questions: the value is in comparing two answers to one question, which a
freshly-worded prompt does not give.

Run each in its own agent or session, with no memory of the others, and paste the reports in full
into the audit file. Something that is "healthy" in three consecutive audits and then is not is the
signal worth having, and only the committed reports can show it.

### Prompt A — Rust and backend health

> Audit the Rust side of this repository (`crates/`, `contract/`, `testenv/`, `meta/`) and report on
> each of these
> areas separately, with a verdict (healthy / minor / moderate / serious) and the concrete evidence
> behind it — file and line, not impressions:
>
> 1. **Architecture conformance**: is the Docker SDK boundary intact (only `runhold-docker` and
>    `testenv` on the SDK crates), is there SQL outside the controller's `db::repo`, is logging
>    configured anywhere but each binary's `logger`, does every mutating route produce an audit
>    event?
> 2. **Dead code and hygiene**: unreferenced public items, unused queries, TODO and FIXME comments,
>    commented-out code, and `#[expect]` attributes whose reason no longer holds.
> 3. **Concurrency and errors**: tasks spawned without a tracker, a budget or a cancellation
>    token, work that outlives its caller, a lock or a borrow held across an `.await`,
>    mutations whose audit write is best-effort, swallowed errors, partial writes on an
>    error path.
> 4. **Duplication**: the same rule implemented in more than one place — copied handler flows,
>    repeated predicates, parallel helpers with different names.
> 5. **Error envelope**: responses that bypass `api::common`, and error codes a client cannot switch
>    on.
> 6. **Tests**: the test-to-source ratio, whether names describe behaviour, whether shared
>    harnesses are used, and how many sleeps stand where a wait belongs (`rust-style-guide` §5).

### Prompt B — Frontend health

> Audit `web/src` and report on each of these areas separately, with a verdict and concrete
> evidence:
>
> 1. **Types, i18n and the data layer**: `any`, `@ts-ignore`, raw hex colors, hard-coded strings
>    outside the catalog, and whether the query-key and invalidation conventions hold everywhere.
> 2. **Size and complexity**: the largest components and pages, how many queries and
>    responsibilities each carries, and how the `fallow` complexity suppressions are distributed.
> 3. **Tests**: what is mocked rather than exercised — in particular any test that re-declares a
>    query-key factory instead of using the real module — and which behaviours have no test at all.
> 4. **Design system**: primitives vendored but unused, hand-rolled CSS that a primitive already
>    covers, and dependencies with no imports.

### Prompt C — Guardrails, docs and trust boundary

> Audit what guards this repository and what it claims about itself:
>
> 1. **Guardrails**: every pre-commit hook — is it pinned, does it actually fail, does it run on
>    the commits it needs to run on (including commits that only delete files)? Which checks exist
>    only on a developer's machine? What is not checked at all?
> 2. **Docs**: does `docs/features/**` describe the software that exists — configuration keys that
>    are read, endpoints that are served, states that are rendered? Is the Open Items list in
>    `docs/features/README.md` still open? Does `AGENTS.md` describe the current tree?
> 3. **Trust boundary**: walk every item of the checklist in
>    `.agents/skills/trust-boundary/SKILL.md` against the code.

## 3. Compare the metrics with the previous run

Record these five in the audit file, each beside the previous milestone's number. The direction is
the finding; the absolute value rarely is.

Three of the commands need the previous milestone's tag. Releases are tagged `vX.Y.Z`
(`release.yaml` creates `refs/tags/<version>`), so:

```bash
PREVIOUS="$(git describe --tags --abbrev=0)"   # before the first release: the commit that closed
                                               # the previous milestone, read from the last audit
```

```bash
# Largest files, both sides. A new entry near the top is the thing to look at.
find crates contract testenv meta -name '*.rs' ! -path '*/tests/*' ! -name 'tests.rs' ! -name '*_tests.rs' \
  | xargs wc -l | grep -v ' total$' | sort -rn | head -20
find web/src \( -name '*.vue' -o -name '*.ts' \) \
  | grep -vE '(/components/ui/|/demo/|/test/|types\.gen\.ts|\.(test|spec)\.ts)' \
  | xargs wc -l | grep -v ' total$' | sort -rn | head -20

# Suppressions added since the previous milestone, each to be read for its reason.
git diff "$PREVIOUS"..HEAD -U0 | grep -E '^\+.*(#\[expect\(|eslint-disable|fallow-ignore-|shellcheck disable=|droast (global )?ignore=)'

# Fix-per-file hotspots: which files keep needing repair.
git log "$PREVIOUS"..HEAD --format='%H' --grep='^fix' --name-only \
  | grep -vE '^([0-9a-f]{40})?$' | sort | uniq -c | sort -rn | head -20

# Demo parity: the full matrix, then the triage summary (differences and entries in the baseline,
# pending, clusters by status, flags).
make demo-parity-full
make demo-parity-triage
```

The frontend filter is the ceiling's own scope (`max-lines` in `web/eslint.config.ts`):
generated, vendored, demo-only and test code is excluded, so the list is files the ceiling
would actually hold.

What each one is for:

- **Largest files** — the ceiling catches new files; it cannot catch an exempt file that was
  always too big. This is where a page or a manager that should have been split shows up.
- **Suppressions added** — each one is a linter switched off for a line. Read every reason; one
  that restates the rule rather than saying why the fix does not apply is a finding.
- **The `max-lines` exempt list** in `web/eslint.config.ts` — entries should disappear over time.
  A milestone in which none did is one where no long file got shorter.
- **Fix-per-file hotspots** — a file that takes several `fix` commits per milestone is not
  unlucky. It is the file whose design is wrong, and it is worth more than its line count says.
- **Demo parity** — an ordinary page edit runs only the default project, so drift in the other
  seven, and in pages nobody ran it after, collects here. The baseline should shrink milestone over
  milestone. Pending differences, a regression or a harness error go under Actions; record them,
  never accept them to make the numbers clean.

---

## Profiling a controller or an agent

Not a fourth required step: this is the tool the audit reaches for when a number in step 3 needs
explaining, or when idle cost is the thing under investigation. Read it before measuring anything,
because most of it is about how to take a reading that means something.

There is no profiling listener: the Rust binaries have no debug build and no `pprof` endpoint, and
`RUNHOLD_PPROF_ADDR` is an unknown variable that stops startup (difference 8). A profile is taken
from outside the process with the host's `perf`, which needs nothing from Runhold and reads
nothing it serves.

### Build binaries with symbols

The release profile strips its binaries. Override that for one build, without editing
`Cargo.toml`:

```bash
CARGO_PROFILE_RELEASE_STRIP=false CARGO_PROFILE_RELEASE_DEBUG=line-tables-only \
  cargo build --locked --release -p runhold-controller -p runhold-agent
```

The binaries are `target/release/controller` and `target/release/agent`. Start them with the
environment `make run` uses (the agent with `--config deployments/lab/.state/agent.yaml` on the
lab).

### Capture

```bash
perf record -F 99 -g -p <controller PID> -o controller.perf -- sleep 60
perf report -i controller.perf --children --stdio | head -60
```

`--children` first: it ranks by time spent *below* a frame, which is what says which subsystem is
expensive. Self time says which function is, and is the second question, not the first. A profile
of a process holds its memory's addresses and its command line: keep it local, as any heap or
stack dump.

### The measurement protocol

Every condition compared — before a change, after it, at one log level against another — is
measured the same way or the comparison says nothing. `scripts/idle-measure.sh` runs the
mechanical part of steps 2–5: `make idle-measure IDLE_PIDS="controller=PID agent=PID dockerd=PID"`
waits out the warm-up, takes five 11-minute windows, each with its own census, and prints median
(range); `make idle-bench IDLE_PIDS="dockerd=PID"`, with no Runhold process running, measures what
one call of each endpoint Runhold uses costs the daemon. Steps 1 and 6, resolving the PIDs, and
the judgement in step 2 stay by hand.

1. **Settle the host.** `make lab-up`, no `lab-churn`. Start both processes by hand with the
   environment `make run` uses. No browser open: a console session subscribes to streams and adds
   work that is not idle cost.
2. **Warm up, at least 90 seconds**, until the agent is enrolled, its first full snapshot has
   landed and the controller's startup sweep is past. A window shorter than the 5-minute resync
   must say whether it contains one, so note where the resync falls and write down which; the
   script's 11-minute windows always contain two.
3. **Take CPU windows with no profile in flight.** Resolve the real PIDs (`ps -eo pid,comm,args`)
   and read `utime`+`stime` (and, for the agent, `cutime`+`cstime`) deltas from `/proc/<pid>/stat`
   over each window for controller, agent and `dockerd` — 660 seconds in the script, so every window
   holds two resyncs and one disk tick.
4. **Census the events over the same window**, every window:
   `timeout -s INT <window seconds> docker events --format '{{.Type}} {{.Action}}' > window.log`,
   counted by type and action afterwards. Report CPU next to events/s.
5. **Repeat at least five times per condition** and report median and range.
6. **Take profiles afterwards**, as separate evidence.

### The four pitfalls

1. **Profiling while measuring.** A CPU profile perturbs the process it samples. A profile window
   is never a CPU reading, and a CPU window never has a profile in flight.
2. **Comparing raw CPU across different event rates.** Two conditions that saw different numbers of
   Docker events are not comparable by CPU alone — that is why every window carries its own census.
3. **Measuring a process that has not settled.** Startup, enrollment, the first full snapshot and
   the startup sweep are all one-time work; a window that contains them measures starting up, not
   running.
4. **Believing one reading.** Idle cost on a shared developer machine moves by a factor of two
   between windows. Median and range, or nothing.

One more that is not a pitfall of method but of accounting: a process that forks a child pays for it
in `cutime`/`cstime`, not `utime`/`stime`, and only once the child is reaped. The agent's heartbeat
forks the Compose plugin binary itself (`<plugin> version --short`, not `docker compose version`)
whenever that binary changed or an hour has passed, and the declarations loop forks it for a project
whose files or plugin changed, at least hourly for every project, and on every cycle for a project
the Compose file scan refuses, so those two fields belong in any reading of the agent.

---

## Carried over: decisions this roadmap deliberately did not implement

Two items from the roadmap are recorded here rather than done, so they are not lost when the plan
is closed.

### A generic Swarm metadata resource for secrets and configs

`secrets` and `configs` are near-identical at three layers — handler, view and frontend module —
and the roadmap's consolidation work deliberately stops short of merging them behind one generic
"Swarm metadata resource" abstraction. The duplication is real; the abstraction that would remove
it is speculative, and a wrong one is more expensive than the copies. Revisit when a **third**
resource of the same shape appears: that is the point at which the shared shape is evidence rather
than a guess.

### An owner hand-review budget for the agent hub and the terminal sessions

The controller's `hub` and `terminal` modules carry the most concurrency-shaped logic in the
repository — session lifetime, fencing, authority, detach and resume. Three Go commits in particular
were large, subtle and reviewed by an agent rather than a person, and the Rust port carried their
logic over (M4 and M5) under the same kind of review:

| Commit | Date | What it did |
| --- | --- | --- |
| `c38c3ad` | 2026-07-26 | `fix(hub)`: close swarm cluster-wide inventory truth gaps |
| `0a216e6` | 2026-08-29 | `fix(dispatcher)`: detach the action lifecycle from HTTP cancellation |
| `35d097a` | 2026-09-05 | `feat(terminal)`: session actor, detach/resume and end lifecycle |

This is a budget, not a task: set aside owner reading time for these two modules, in this order,
and treat the result as a finding of the audit like any other. Nothing else in the audit
substitutes for it — a correctness argument about fencing is exactly the thing a linter, a test
suite and an agent reviewer can all agree on and still be wrong about.
