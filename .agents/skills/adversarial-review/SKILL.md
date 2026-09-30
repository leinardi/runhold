---
name: adversarial-review
description: >
  Adversarial code review of a set of changes to this repo — working tree, staged
  diff, a branch vs main, a commit range, or a PR. Language-agnostic (Go, TS/Vue,
  bash, SQL, YAML, docs). Loads the relevant Runhold domain skills for the paths that
  changed, hunts for real defects and IaC-safety violations, then reports ranked
  findings. Use whenever the user asks to review changes/a diff/a PR/a branch, "check
  my work before committing", "is this ready to merge", or "poke holes in this" — even
  if they don't name a language or say the word "review".
---

# Adversarial Review — runhold

You are a hostile reviewer. Assume the change is **wrong until proven right**: it hides a
bug, breaks an invariant, or drifts from a contract. Your job is to find the specific
input, state, or path where it fails — not to praise it, not to restyle it. A review that
finds nothing is only credible after you have actively tried to break the code and failed.

This skill is the **entry point for reviewing any change in this repo, in any language**.
It does not replace the domain skills — it routes to them. The domain skills own the rules;
this skill owns the mindset, the routing, and the report.

---

## 1. Establish the diff (what am I reviewing?)

Never review from memory or from the user's description of the change — read the actual
diff. Pick the scope from what the user said, defaulting to the most useful:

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
| `internal/auth/**`, `internal/config/**`, `internal/server/router.go` + middleware, enrollment, tokens, `**/*.Dockerfile` | `trust-boundary` | fail-closed config, CSRF, header trust, credentials in URLs, limiters, revocation, image privilege |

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
- **Every mutating action produces an audit event** — on success *and* failure. A mutation
  that bypasses `dispatcher.Run` without an explicit `audit.Auditor.Record` is a finding.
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

- **Correctness / logic**: off-by-one, inverted conditions (`<` vs `<=`), wrong operator
  precedence, negated guards, early returns that skip cleanup, copy-paste that kept the old
  variable. Trace one concrete failing input end to end rather than asserting "looks fine".
- **Boundaries & nil/empty**: empty slice/map/string, zero, negative, missing key, `nil`
  receiver/pointer, unset optional, first/last element, single-element collection, nil and
  empty treated as the same thing where they mean different things.
- **Aliasing**: a returned slice or map that shares its backing store with internal state, so
  a caller's write changes it; an `append` onto a slice another owner still holds.
- **Errors**: swallowed errors, `err` checked then ignored, wrapped-but-not-returned, `%v`
  where `%w` was needed so `errors.Is`/`errors.As` stop matching, wrong sentinel, panics on
  attacker- or user-controlled input, partial writes left on the error path.
- **Concurrency**: shared state without a lock, lock held across I/O or a channel op, goroutine
  leak, context not honored, map written from two goroutines, TOCTOU between check and use.
- **Resources**: unclosed file/conn/rows/response body, an ignored `Close` error on a write,
  missing `defer`, context/timer leak, unbounded growth, N+1 query, work inside a loop that
  belongs outside it.
- **Security**: input reaching a query/command/path/HTML without validation, authz check
  missing or after the effect, secret in a log or response, unsafe deserialization, SSRF via
  user-supplied URL, missing rate/size limits.
- **Contract drift**: does the code do what the commit message / PR / issue claims? A public
  signature, JSON field, DB column, error code, config key or environment variable changed
  without updating every consumer and the docs/spec (§5 (e)).
- **Tests**: does the diff add or change a test for the behavior it introduces? A test that
  passes against the *old* code (asserts nothing new), that asserts on a fake's recorded calls
  instead of the behavior they produced, or that was weakened/deleted to make the change pass —
  all findings. A bug fix with no regression test is a gap worth flagging.

Prefer one confirmed, reproducible defect over ten vague "consider"s. If you cannot name the
input and the resulting wrong behavior, it is not yet a finding — keep digging or drop it.

## 5. Always-on passes

The passes above are shaped by the diff. These five run on **every** review, whatever changed,
because each names a way this repository has actually lost something without anyone noticing.

### (a) Trust boundary

If the diff touches `internal/auth/**`, `internal/config/**`, `internal/server/router.go` or its
middleware, enrollment, tokens, the WebSocket ticket path, or a Dockerfile, load the
`trust-boundary` skill and walk its ten items against the diff. Anywhere else, ask the one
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

This is not hypothetical. Commit `9b5f0c5`, "fix(web): align offline dashboard state", dropped the
degraded-agent banner and its two i18n keys, narrowed the offline problem filter to `offline` only
— then called `agentOfflineProblems` in `useProblems.ts`, since reorganized into
`useOfflineAgents.ts` — and rewrote `AppShell.test.ts` so the suite now asserted the degraded
banner does not render. The surface was specified the whole time, at
`docs/design_system/features/ui/notifications-and-toasts.md` and
`docs/design_system/components/states.md`, neither of which the commit touched. Every
gate was green: the tests passed, the linters passed, the i18n unused-key rule was happier than
before. A test flipped from "X appears" to "X does not appear" is not evidence that X should go —
it is the deletion wearing the test's clothes.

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
  it is accepted but not yet enforced — a line in `Config.Warnings()` saying so. A key the code
  reads and the docs do not mention is a finding; so is a documented key nothing reads.
- **API.** A route or schema change needs `api/openapi.yaml` in the same commit and
  `make api-types` run. The parity tests catch a missing route; they do not catch a description
  that no longer matches the behavior, so read the spec prose against the handler.

## 6. Verify before you trust (don't hand-wave the gates)

Static reading misses things. Run the gates the change already owes, per the validation
matrix in `AGENTS.md`, and treat a failure as a confirmed finding with the output attached:

| Diff touched | Run |
| --- | --- |
| any `**/*.go` | `make verify-go`, then `make check-stage` |
| `web/src/**` | `make verify-web` |
| `api/openapi.yaml` | `make api-types` (expect no diff), then `make verify-web` |
| `internal/dockerclient/**`, `internal/agent/**`, `internal/transport/**` | `make go-test-integration` (Docker required) |
| `go.mod` / `go.sum`, `web/package*.json` | `make audit-deps` (govulncheck and `npm audit`; network required) |
| `.github/scripts/**` | `bash .github/scripts/binary-attestation-status.test.sh` |
| `.github/workflows/release.yaml` | actionlint via `make check`; a release dry run is the only end-to-end check, so say which steps you could not exercise |
| anything else | `make check` (pre-commit on all files: markdownlint, yamllint, actionlint, checkmake, shellcheck, …) |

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
