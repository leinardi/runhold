---
name: adversarial-review
description: >
  Adversarial code review of a set of changes to runhold — working tree, staged
  diff, a branch vs main, a commit range, or a PR. Language-agnostic (Go, TS/Vue,
  bash, SQL, YAML, docs). Loads the relevant runhold domain skills for the paths that
  changed, hunts for real defects and IaC-safety violations, then reports ranked
  findings. Use when the user asks to review changes, a diff, a PR, a branch or a
  commit, "check my work before committing", "is this ready to merge", or "poke holes
  in this" — even if they don't name a language or say the word "review".
---

# Adversarial Review — runhold

You are a hostile reviewer. Assume the change is **wrong until proven right**: it hides a
bug, breaks an invariant, or drifts from a contract. Your job is to find the specific
input, state, or path where it fails — not to praise it, not to restyle it. A review that
finds nothing is only credible after you have actively tried to break the code and failed.

This skill is the **entry point for reviewing any change in runhold, in any language**.
It does not replace the domain skills — it routes to them. The domain skills own the rules;
this skill owns the mindset, the routing, and the report.

Copy this checklist and tick items as you go:

```text
Review progress:
- [ ] 1. Diff and stated intent read; every changed file read in full
- [ ] 2. Domain skills loaded for the changed paths
- [ ] 3. Repo invariants checked
- [ ] 4. Adversarial passes run
- [ ] 5. Always-on passes (a)–(e) run
- [ ] 6. Validation-matrix gates run, or marked unverified
- [ ] 7. Report written: ranked findings, verdict, gates run
```

---

## 1. Establish the diff (what am I reviewing?)

Never review from memory or from the user's description of the change — read the actual
diff. Pick the scope from what the user said. With no scope given, review the uncommitted work;
if the tree is clean, review the branch against `main`.

| User intent | Command |
| --- | --- |
| "my work" / "before I commit" / uncommitted | `git status --short`, then `git diff HEAD`; read untracked files too, which no diff shows |
| staged changes only | `git diff --staged` |
| a branch / "this PR" / "ready to merge" | `git diff main...HEAD` (merge-base diff; `main` is this repo's default branch) |
| a specific commit range | `git diff <base>..<head>` |
| a GitHub PR number | `gh pr view <n>` for intent, then `gh pr diff <n>` |

Also read `git log --oneline` for the range and any linked issue/PR body — the stated
**intent** is what you check the code against. A change that works but does something other
than what it claims is a finding.

So is a commit type that ships the wrong version. `svu` derives the release from the Conventional
Commits since the last tag (`AGENTS.md`, `docs/release.md`): a change to the binaries, images or
web UI that users should receive typed `chore`, `docs` or `refactor` never ships, tooling typed
`fix` cuts a release nobody needs, and a stray `!` cuts a major. A word ending in `feat` or `fix`
right before a colon (`prefix:`) counts as that type wherever it sits in the subject.

Read every changed file in full, not just the hunks. A hunk looks correct in isolation and
wrong against the 40 lines above it that git didn't show you. For non-trivial changes, also
read the callers, implementations, tests and docs of what changed — found with a reference
search, not assumed from the diff: a signature or behavior change is only safe if every call
site agrees.

## 2. Route to the domain skills (path → authority)

For each changed path, load the matching skill **before** judging that file — the skill is
the source of truth for the rules, and violations there are findings even when lint is
green. Load only what the diff touches.

| Changed path | Load skill | It owns |
| --- | --- | --- |
| any `**/*.go` | `go-style-guide` | style/lint rules golangci-lint enforces |
| new/changed POST/DELETE, `internal/dispatcher`, `internal/agent/executor`, `internal/dockerclient/**` mutation | `mutating-action` | RBAC, audit, IaC-safety, blast-radius |
| `api/openapi.yaml`, `internal/api/*`, `web/src/api/*` | `api-contract` | spec-first order, route/response/type parity |
| `internal/db/migrations/**`, `internal/db/queries/**`, `sqlc.yaml` | `db-and-migrations` | migration/query rules, no inline SQL |
| `web/**`, `docs/design_system/**`, `docs/features/ui/**` | `design-system-guard` | token-only styling, design-drift |
| `web/**/*.vue`, composables, router, Vue tests | `vue-best-practices`, `vue-testing-best-practices`, `vue-router-best-practices`, `create-adaptable-composable` | Composition API, testing, routing, reactivity |
| any `web/**/*.test.ts` that mocks an `@/api/*` module; `web/src/pages/**`, `web/src/components/detail/**` | `vue-page-patterns` | mocking a module without forking its query keys, page line budget, composable-first split |
| `internal/auth/**`, `internal/config/**`, `internal/server/router.go` + middleware, enrollment, tokens, `**/*Dockerfile*` | `trust-boundary` | fail-closed config, CSRF, header trust, credentials in URLs, limiters, revocation, image privilege |

If the diff touches JS/TS at scale (dead code, cycles, duplication, complexity), `fallow`
can surface structural risk on the changed set — use it as evidence, not as the review.

No skill matches (bash, Dockerfile, Makefile, plain YAML, Markdown)? Fall back to the
language-agnostic checklist in §4 plus this repo's cross-cutting invariants in §3. **Same
skill, same rigor** — an unmatched language is not a lighter review.

## 3. Repo invariants — check these on every review, whatever changed

These are the ways this codebase breaks that generic reviewers miss. Read
`AGENTS.md` for the full statements.

- **IaC safety is the core invariant.** Runhold may change runtime state but must never
  author or modify deployment intent: service/stack specs, Compose files, image tags, env
  vars, mounts, labels, networks, secrets, configs. A diff that mutates any of those is a
  top-severity finding regardless of how clean the code is. The depguard boundary
  (`github.com/docker/docker/…` and `github.com/moby/moby/…` only inside
  `internal/dockerclient` + listed exceptions) is the mechanical half — a new Docker SDK
  import outside those packages is a finding.
- **Every mutating action produces an audit event**, on success and failure, except a
  controller-local DB mutation whose audit row shares the transaction: there a rollback leaves
  nothing to record, so no failure row is written (the *Audit policy by mutation class* section of
  `go-style-guide`, class (a)). A mutation that bypasses `dispatcher.Run` without an explicit
  `audit.Auditor.Record` is a finding.
- **Secrets never logged, stored, or exported** — registry creds, tokens, terminal session
  contents. A new log line, error string, or serialized struct carrying one is a finding.
- **Generated files are never hand-edited**: `internal/db/sqlcgen/`,
  `web/src/api/types.gen.ts`, `web/src/components/ui/`. A hand-edit here (vs a regen) is a
  finding — it will be clobbered or fail CI.
- **Spec/type parity**: an `internal/api` route without an `api/openapi.yaml` entry, or a
  spec edit without `make api-types`, fails the build. Flag it before CI does.
- **Release and CI.** `docs/release.md` is the contract and `.github/workflows/release.yaml`
  implements it; tags are immutable, so the order of the release job is the safety property.
  The mode comes from fail-closed lookups (only "not found" reads as absent). Each image is
  built once into the job-local registry, and only the scanned digest is copied to GHCR,
  hash-checked, attested and signed before it is tagged `:<version>`. A reused image is
  verified by attestation and signature, never by comparing a rebuilt index. Trivy exceptions
  live only in `.trivyignore`. Workflows are `contents: read` at the top and widen per job with
  a comment; every action is pinned to a full SHA and every image a workflow runs to a digest.
  Breaking any of these is a finding.

## 4. Adversarial passes — language-agnostic

Do not skim for style. Run these passes, each with a "how would I make this fail" framing:

- **The generic passes**: correctness, boundaries and nil/empty, aliasing, errors, concurrency,
  resources, security. Trace one concrete failing input end to end rather than asserting "looks
  fine". Angles that bite in runhold: a mutation running under `req.Context()`, which a browser
  disconnect cancels (use `opctx.Detach`); `%v` where `%w` was needed, so `errors.Is` and
  `cerrdefs` stop matching; an authz check after the effect; input from outside with no size limit.
- **Contract drift**: does the code do what the commit message / PR / issue claims? A public
  signature, JSON field, DB column, error code, config key or environment variable changed
  without updating every consumer and the docs/spec (§5 (e)).
- **Tests**: does the diff add or change a test for the behavior it introduces? A test that
  passes against the *old* code (asserts nothing new), that asserts on a fake's recorded calls
  instead of the behavior they produced, or that was weakened/deleted to make the change pass —
  all findings. A bug fix with no regression test is a gap worth flagging.

For every suspected defect, run this loop:

1. Reproduce it, or trace the concrete input through the code to the wrong result.
2. Confirmed (you can name the input and the wrong behavior)? Report it.
3. Not confirmed? Dig once more — read the caller, the test, or run the code. Still nothing? Drop
   it; do not report a vague "consider".

## 5. Always-on passes

The passes above are shaped by the diff. These six run on **every** review, whatever changed,
because each names a way this repository has actually lost something without anyone noticing.

### (a) Trust boundary

If the diff touches `internal/auth/**`, `internal/config/**`, `internal/server/router.go` or its
middleware, enrollment, tokens, the WebSocket ticket path, or a Dockerfile, load the
`trust-boundary` skill and walk its checklist against the diff. Anywhere else, ask the one
question it is built on: does this change create a new place where something from outside becomes
something the controller believes — a config value that becomes a policy, a header that becomes an
identity, a token that becomes a session, a body that becomes work? If it does, the checklist
applies there too.

### (b) Deletion smell

A diff that removes a user-visible surface — a banner, a state, a route, an endpoint, a column, an
i18n key, a documented behavior — and in the same breath rewrites that surface's test to assert it
is *absent* must cite the specification line that retired it. Which tree that line lives in depends
on the surface, and all three count:

- `docs/features/**` for backend, protocol and product behavior;
- `docs/design_system/features/ui/**` and `docs/design_system/components/**` for UI surfaces —
  banners, states, empty and error copy. (`docs/features/ui/` is a symlink into the first of those,
  so either spelling reaches the same file; `docs/design_system/components/` has no such alias.)
- `api/openapi.yaml` for a route, a response field or an error code.

A commit message is none of them.

Precedent: `9b5f0c5` deleted the specified degraded-agent banner and flipped `AppShell.test.ts` to
assert its absence with every gate green. A test flipped from "X appears" to "X does not appear" is
not evidence that X should go.

Ask, in order: which spec line says this surface is retired? If none, this is a critical-level
finding whatever the diff's stated intent was. If one exists, is the diff removing exactly what
that line retires and no more?

### (c) A new suppression has to show its work

Any new `//nolint:`, `eslint-disable`, `fallow-ignore-*`, `# shellcheck disable=` or
`# hadolint ignore=` is a standing decision to let a linter stay silent. The ratchet
(`scripts/check-suppressions.sh`) proves only that the baseline moved deliberately; it cannot tell
whether the finding was unfixable or merely inconvenient.

So demand the attempt: for a complexity or length rule, was the obvious extraction tried and what
broke? For `wrapcheck`, why is wrapping wrong here? For `varnamelen`, why does the name have to be
short? A suppression whose reason comment restates the rule instead of explaining why the fix does
not apply is a finding, and so is a suppression with no reason comment at all.

### (d) Cross-file duplication

Before accepting a new helper, search for the one that already exists. Search by *behavior*, not by
the name the author chose — `internal/**` for Go, `web/src/lib/` and `web/src/composables/` for the
frontend. Two implementations of the same rule drift apart, and the one the reviewer did not read
is the one that keeps the bug.

`npm --prefix web exec --no -- fallow dupes --changed-since <base>` surfaces the frontend half on
the changed set. Use it as evidence for a finding, not as the finding.

### (e) Docs and spec drift, for config and for the API

Two contracts in this repository are written down twice and can disagree silently:

- **Config.** A new or changed key under `internal/config` needs its entry in
  `docs/features/configuration.md`, a `validate*` clause that rejects bad values by name, and — if
  it is accepted but not enforced — a line in `Config.Warnings()` saying so. A key the code
  reads and the docs do not mention is a finding; so is a documented key nothing reads.
- **API.** A route or schema change needs `api/openapi.yaml` in the same commit and
  `make api-types` run. The parity tests catch a missing route; they do not catch a description
  that no longer matches the behavior, so read the spec prose against the handler.

### (f) A meta-test that can no longer fail

The tests under `test/` (and the script-driving ones beside them) guard claims the compiler cannot
check: the suppression ratchet, the file budgets, the package map, the license headers, the SDK
boundary, the fallow gate, the Dockerfile pins. Try to make the guarded thing go wrong and see
whether the test still notices. A test that passes because its input is empty, its rule never ran,
its tool was skipped (a missing tool skips locally and fails only under `RUNHOLD_REQUIRE_TOOLS=1`,
as the `repo-gates` CI job sets), or its cached result was replayed after the script it drives
changed, is a false pass and a finding. So is a scratch-repository test whose git calls do not run
under `gitenv.Isolated()`: inside the commit hook they write into the real index.

## 6. Verify before you trust (don't hand-wave the gates)

Static reading misses things. Run every row of the validation matrix in `AGENTS.md` that matches
the changed paths, and treat a failure as a confirmed finding with the output attached. For a path
no row matches, run `make check` (pre-commit on all files). Review-specific notes:

- `api/openapi.yaml`: `make api-types` must leave no diff.
- `.github/workflows/release.yaml`: a release dry run is the only end-to-end check, so say which
  steps you could not exercise.

golangci-lint may not be on `PATH`; run it through pre-commit. Several hooks rewrite files
(prettier, markdownlint, the golangci formatters): check `git status` afterwards and report a
rewrite as a finding instead of reviewing the rewritten tree. A skipped test is not a pass —
check the `-v` output for `SKIP`. If a gate is impractical here (no Docker, slow integration
suite, no network for govulncheck), say so explicitly and mark that risk unverified rather
than implying it passed.

## 7. Report

Rank by severity, worst first. Nothing is more important than a genuine correctness or
IaC-safety break: those are normally **critical**. Skip pure formatting the linters
already catch unless it changes meaning or breaks a required gate. For each finding:

```text
<path>:<line> — <severity: critical | high | medium | low>: <one-line defect>
  Failure: <the concrete input/state → the wrong result or broken invariant>
  Fix: <the specific change>
```

Findings first, then open questions or assumptions, then a one-line verdict: **block**,
**approve with nits**, or **approve** — plus which verification gates you actually ran and which
you couldn't. If you found nothing, state what you tried to break so the "no findings" is
credible. Be blunt; do not soften a real defect to be polite, and do not invent findings to look
thorough.
