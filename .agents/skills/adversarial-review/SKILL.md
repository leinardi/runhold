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
| "my work" / "before I commit" / uncommitted | `git status` then `git diff HEAD` (add `git diff --staged` if staged) |
| a branch / "this PR" / "ready to merge" | `git diff main...HEAD` (merge-base diff; use the repo's default branch) |
| a specific commit range | `git diff <base>..<head>` |
| a GitHub PR number | `gh pr diff <n>` (and `gh pr view <n>` for intent) |

Also read `git log --oneline` for the range and any linked issue/PR body — the stated
**intent** is what you check the code against. A change that works but does something other
than what it claims is a finding.

Read every changed file in full, not just the hunks. A hunk looks correct in isolation and
wrong against the 40 lines above it that git didn't show you. For non-trivial changes, also
read the callers of what changed — a signature or behavior change is only safe if every
call site agrees.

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
  (`github.com/docker/docker` only inside `internal/dockerclient` + listed exceptions) is
  the mechanical half — a new Docker SDK import outside those packages is a finding.
- **Every mutating action produces an audit event** — on success *and* failure. A mutation
  that bypasses `dispatcher.Run` without an explicit `audit.Auditor.Record` is a finding.
- **Secrets never logged, stored, or exported** — registry creds, tokens, terminal session
  contents. A new log line, error string, or serialized struct carrying one is a finding.
- **Generated files are never hand-edited**: `internal/db/sqlcgen/`,
  `web/src/api/types.gen.ts`, `web/src/components/ui/`. A hand-edit here (vs a regen) is a
  finding — it will be clobbered or fail CI.
- **Spec/type parity**: an `internal/api` route without an `api/openapi.yaml` entry, or a
  spec edit without `make api-types`, fails the build. Flag it before CI does.

## 4. Adversarial passes — language-agnostic

Do not skim for style. Run these passes, each with a "how would I make this fail" framing:

- **Correctness / logic**: off-by-one, inverted conditions (`<` vs `<=`), wrong operator
  precedence, negated guards, early returns that skip cleanup, copy-paste that kept the old
  variable. Trace one concrete failing input end to end rather than asserting "looks fine".
- **Boundaries & nil/empty**: empty slice/map/string, zero, negative, missing key, `nil`
  receiver/pointer, unset optional, first/last element, single-element collection.
- **Errors**: swallowed errors, `err` checked then ignored, wrapped-but-not-returned,
  wrong sentinel, panics on attacker- or user-controlled input, partial writes left on the
  error path.
- **Concurrency**: shared state without a lock, lock held across I/O or a channel op, goroutine
  leak, context not honored, map written from two goroutines, TOCTOU between check and use.
- **Resources**: unclosed file/conn/rows/response body, missing `defer`, context/timer leak,
  unbounded growth, N+1 query, work inside a loop that belongs outside it.
- **Security**: input reaching a query/command/path/HTML without validation, authz check
  missing or after the effect, secret in a log or response, unsafe deserialization, SSRF via
  user-supplied URL, missing rate/size limits.
- **Contract drift**: does the code do what the commit message / PR / issue claims? Public
  signature, JSON field, DB column, error code, or config key changed without updating every
  consumer and the docs/spec.
- **Tests**: does the diff add or change a test for the behavior it introduces? A test that
  passes against the *old* code (asserts nothing new), that tests mocks instead of behavior,
  or that was weakened/deleted to make the change pass — all findings. A bug fix with no
  regression test is a gap worth flagging.

Prefer one confirmed, reproducible defect over ten vague "consider"s. If you cannot name the
input and the resulting wrong behavior, it is not yet a finding — keep digging or drop it.

## 5. Verify before you trust (don't hand-wave the gates)

Static reading misses things. Run the gates the change already owes, per the validation
matrix in `AGENTS.md`, and treat a failure as a confirmed finding with the output attached:

| Diff touched | Run |
| --- | --- |
| any `**/*.go` | `make verify-go`, then `make check-stage` |
| `web/src/**` | `make verify-web` |
| `api/openapi.yaml` | `make api-types` (expect no diff), then `make verify-web` |
| `internal/dockerclient/**`, `internal/agent/**`, `internal/transport/**` | `make go-test-integration` (Docker required) |

If a gate is impractical here (no Docker, slow integration suite), say so explicitly and
mark that risk unverified rather than implying it passed.

## 6. Report

Rank by severity, worst first. Nothing is more important than a genuine correctness or
IaC-safety break; skip pure formatting the linters already catch unless it changes meaning.
For each finding:

```
<path>:<line> — <severity: blocker | high | medium | low>: <one-line defect>
  Failure: <the concrete input/state → the wrong result or broken invariant>
  Fix: <the specific change>
```

End with a one-line verdict: **block**, **approve with nits**, or **approve** — plus which
verification gates you actually ran and which you couldn't. If you found nothing, state what
you tried to break so the "no findings" is credible. Be blunt; do not soften a real defect to
be polite, and do not invent findings to look thorough.
