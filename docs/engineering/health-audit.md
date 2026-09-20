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
4. **Metrics** — the four readings from step 3, each beside the previous milestone's number.
5. **Actions** — what this audit changed or scheduled, and what was deliberately left.

---

## 1. Run `make audit-deps`, and triage what it finds

```bash
make audit-deps
```

That is the source-aware `govulncheck` over every Go package, plus `npm audit --audit-level=high`
for `web/` and for the gitignored local `scripts/` root when it is installed. The commit hooks run
the same targets, but only when a dependency file changes, so they say nothing about a CVE
disclosed against a dependency nobody has touched. This run is the one that does.

**Every finding is triaged before the milestone closes.** Triage means one of three answers,
written into the audit file's dependency-triage table:

- upgraded, with the commit;
- no fix published, recorded with the advisory ID and what the exposure actually is;
- not applicable, with the reason — not "looks unrelated".

One caveat that produces a false alarm otherwise: `govulncheck` reports standard-library findings
against the **locally installed** Go toolchain, not against the `go` directive. A wall of
`Found in: net/http@go1.x.y` means the local Go is behind — upgrade it and re-run before writing
anything down.

## 2. Re-run the three audit prompts

The assessment that produced this roadmap was three separate passes, each over a different part of
the repository, each asked to report on a fixed set of areas. They are written out below so the
next run asks the same questions: the value is in comparing two answers to one question, which a
freshly-worded prompt does not give.

Run each in its own agent or session, with no memory of the others, and paste the reports in full
into the audit file. Something that is "healthy" in three consecutive audits and then is not is the
signal worth having, and only the committed reports can show it.

### Prompt A — Go and backend health

> Audit the Go side of this repository (`cmd/`, `internal/`, `test/`) and report on each of these
> areas separately, with a verdict (healthy / minor / moderate / serious) and the concrete evidence
> behind it — file and line, not impressions:
>
> 1. **Architecture conformance**: is the Docker SDK boundary intact, is there raw SQL outside
>    `internal/db`, is logging configured anywhere but `internal/logger`, does every mutating
>    route produce an audit event?
> 2. **Dead code and hygiene**: unreferenced exported functions, unused query wrappers, TODO and
>    FIXME comments, commented-out code, and `nolint` directives whose reason no longer holds.
> 3. **Concurrency and errors**: goroutines without a budget or a context, work that outlives its
>    caller, mutations whose audit write is best-effort, swallowed errors, partial writes on an
>    error path.
> 4. **Duplication**: the same rule implemented in more than one place — copied handler flows,
>    repeated predicates, parallel helpers with different names.
> 5. **Error envelope**: responses that bypass `apierr`, and error codes a client cannot switch on.
> 6. **Tests**: the test-to-source ratio, whether names describe behaviour, whether shared
>    harnesses are used, and how many `time.Sleep` calls stand where a wait belongs.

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
>    are read, endpoints that are served, states that are rendered? Is `STATUS.md` accurate? Does
>    `AGENTS.md` describe the current tree?
> 3. **Trust boundary**: walk `.agents/skills/trust-boundary/SKILL.md` against the code — config
>    that fails open, unvalidated enum-like values, ambient-credential mutations without CSRF
>    defence, header trust without proof of source, long-lived credentials in URLs, unbounded
>    limiters, revocation that leaves live sessions running, unauthenticated endpoints without a
>    size limit or a strict decode, spec and implementation disagreeing, and image privilege.

## 3. Compare the metrics with the previous run

Record these four in the audit file, each beside the previous milestone's number. The direction is
the finding; the absolute value rarely is.

Three of the commands need the previous milestone's tag. Releases are tagged `vX.Y.Z`
(`release.yaml` creates `refs/tags/<version>`), so:

```bash
PREVIOUS="$(git describe --tags --abbrev=0)"   # before the first release: the commit that closed
                                               # the previous milestone, read from the last audit
```

```bash
# Largest files, both sides. A new entry near the top is the thing to look at.
find internal cmd -name '*.go' ! -name '*_test.go' \
  | xargs wc -l | grep -v ' total$' | sort -rn | head -20
find web/src \( -name '*.vue' -o -name '*.ts' \) \
  | grep -vE '(/components/ui/|/demo/|/test/|types\.gen\.ts|\.(test|spec)\.ts)' \
  | xargs wc -l | grep -v ' total$' | sort -rn | head -20

# Per-rule suppression counts, and what moved since the previous milestone.
cat .suppressions-baseline
git diff "$PREVIOUS"..HEAD -- .suppressions-baseline

# File budgets: how many entries are left, and whether any grew.
git diff "$PREVIOUS"..HEAD -- .file-budgets

# Fix-per-file hotspots: which files keep needing repair.
git log "$PREVIOUS"..HEAD --format='%H' --grep='^fix' --name-only \
  | grep -vE '^([0-9a-f]{40})?$' | sort | uniq -c | sort -rn | head -20
```

The frontend filter is the ceiling's own scope (AGENTS.md, "Frontend files have a line ceiling"):
generated, vendored, demo-only and test code is excluded, so the list is files the budget rule
would actually hold.

What each one is for:

- **Largest files** — the ceiling catches new files; it cannot catch a budgeted file that was
  always too big. This is where a page or a manager that should have been split shows up.
- **Per-rule suppression counts** — a count that only ever rises is a linter being switched off one
  line at a time. A rule whose count grew this milestone deserves the question of why.
- **File budgets** — entries should disappear over time. A milestone in which none did is one where
  no long file got shorter.
- **Fix-per-file hotspots** — a file that takes several `fix` commits per milestone is not
  unlucky. It is the file whose design is wrong, and it is worth more than its line count says.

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

### An owner hand-review budget for `internal/transport/hub` and `internal/terminal`

These two packages carry the most concurrency-shaped logic in the repository — session lifetime,
fencing, authority, detach and resume — and three commits in particular are large, subtle and were
reviewed by an agent rather than a person:

| Commit | Date | What it did |
| --- | --- | --- |
| `c38c3ad` | 2026-07-26 | `fix(hub)`: close swarm cluster-wide inventory truth gaps |
| `0a216e6` | 2026-08-29 | `fix(dispatcher)`: detach the action lifecycle from HTTP cancellation |
| `35d097a` | 2026-09-05 | `feat(terminal)`: session actor, detach/resume and end lifecycle |

This is a budget, not a task: set aside owner reading time for these two packages, in this order,
and treat the result as a finding of the audit like any other. Nothing else in the audit
substitutes for it — a correctness argument about fencing is exactly the thing a linter, a test
suite and an agent reviewer can all agree on and still be wrong about.
