---
name: adversarial-review
description: >
  Adversarial code review of a set of changes to runhold — working tree, staged
  diff, a branch vs main, a commit range, or a PR. Language-agnostic (Rust, TS/Vue,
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

This skill routes to the domain skills rather than replacing them: they own the rules. Read
`AGENTS.md` first and check the diff against it.

## Scope

When invoked directly: review the scope the user gives (`gh pr view <n>` for intent, then `gh pr
diff <n>`); with none, the uncommitted work (`git diff HEAD` plus untracked files, which no diff
shows); on a clean tree, `git diff main...HEAD`. Never review from a description of the change.

Read the stated **intent** (`git log --oneline` for the range, any linked issue or PR body): a
change that works but does something other than what it claims is a finding. Read every changed
file in full, not just the hunks, and for non-trivial changes the callers, implementations,
tests and docs of what changed, found with a reference search, not assumed from the diff: a
signature or behavior change is only safe if every call site agrees.

## Authority (domain skills for the changed paths)

Each project skill names the paths it owns in its description (`rust-style-guide`,
`mutating-action`, `api-contract`, `db-and-migrations`, `design-system-guard`, `design-sync`,
`vue-page-patterns`, `trust-boundary`, and the vendored Vue skills); for Rust, also
`beautiful-rust:rust-best-practices`. Load the ones the diff touches
**before** judging those files: the skill is the source of truth for its rules, and a violation
there is a finding even when lint is green. For JS/TS at scale, `fallow` can surface structural
risk on the changed set — evidence, not the review.

No skill matches (bash, Makefile, plain YAML, Markdown)? Use the invariants and passes below.
**Same rigor** — an unmatched language is not a lighter review.

## Repository invariants — check these on every review, whatever changed

Check the diff against every item of the Rules section of `AGENTS.md`. A change to declared
deployment intent (IaC safety) is top-severity regardless of how clean the code is; a Docker SDK
dependency outside the crate-graph boundary (`runhold-docker` and `testenv`), a new
`#[expect(clippy::disallowed_methods)]` without an IaC review, a mutation without its audit event, a
secret reaching a log or a serialized struct, and a hand-edit to a generated tree are findings too.
One exception to the SHA pins: `.github/workflows/ai-review.yaml` calls
`leinardi/ai-code-review@v1`, the maintainer's own reviewer, on `pull_request_target`; it runs no
code of the pull request.
For release and CI changes, [`docs/internal/release.md`](../../../docs/internal/release.md) is the
contract that `.github/workflows/release.yaml` implements: tags are immutable, so the order of the
release job is the safety property. So is the split of its jobs: the binaries and the web UI are
compiled only in the `build` job, with `contents: read`, no `release` environment, no secret and no
registry login, while the `release` job compiles nothing (no cargo, zig, npm or make, in a step or
in `scripts/release-images.sh`, and no image target but `prebuilt`) and restores no Actions cache.
Anything that gives the first access, or the second a build, is critical (`meta/tests/release.rs`).
The release job takes a built binary only from a `build` that succeeded, by its attempt and sha256,
and only when none is published, and its condition names no result of `build`, so a recovery that
rebuilds nothing survives a failed one.

- **Commit type matches whether it ships.** `svu` derives the release from the Conventional
  Commits since the last tag (`AGENTS.md`, `docs/internal/release.md`): a change to the binaries, images
  or web UI that users should receive typed `chore`, `docs` or `refactor` never ships, tooling
  typed `fix` cuts a release nobody needs, and a stray `!` cuts a major. A word ending in `feat`
  or `fix` right before a colon (`prefix:`) counts as that type wherever it sits in the subject.

## Adversarial passes

Beyond the generic passes (logic, nil and empty input, aliasing, errors, concurrency, resources,
security), run these with a "how would I make this fail" framing, and name one concrete failing
input per candidate rather than asserting "looks fine". Angles that bite in runhold: a mutation
run inside the handler's own future, which a browser disconnect drops (detach it through the
dispatcher, `rust-style-guide` §2); an error mapped to text where its kind was needed, so a
caller's match on the error stops matching; a lock guard or a borrow held across an `.await`; an
authz check after the effect; input from outside with no size limit.

- **Contract drift:** a public signature, JSON field, DB column, error code, config key or
  environment variable changed without updating every consumer and the docs/spec (*Docs and spec
  drift* below).
- **Tests:** a test that passes against the *old* code, that asserts on a fake's recorded calls
  instead of the behavior they produced, or that was weakened or deleted to make the change pass
  is a finding. A bug fix with no regression test is a gap worth flagging.

## Always-on passes

The passes above are shaped by the diff. These six run on **every** review, whatever changed,
because each names a way this repository has actually lost something without anyone noticing.

### (a) Trust boundary

If the diff touches the controller's `auth`, `config`, `clientip`, `ratelimit` or `wsticket`
modules, `http/**` (the route table, the auth checks or the middleware), enrollment, tokens, the
WebSocket ticket path, the agent's config, or a Dockerfile, load the
`trust-boundary` skill and walk its checklist against the diff. Anywhere else, ask the one
question it is built on: does this change create a new place where something from outside becomes
something the controller believes — a config value that becomes a policy, a header that becomes an
identity, a token that becomes a session, a body that becomes work? If it does, the checklist
applies there too.

### (b) Deletion smell

A diff that removes a user-visible surface — a banner, a state, a route, an endpoint, a column, an
i18n key, a documented behavior — and in the same breath rewrites that surface's test to assert it
is *absent* must cite the specification line that retired it. Which tree that line lives in depends
on the surface, and both count:

- `docs/features/**` for backend, protocol, product behavior and UI surfaces — banners, states,
  empty and error copy;
- `api/openapi.yaml` for a route, a response field or an error code.

A commit message is none of them.

Precedent: `9b5f0c5` deleted the specified degraded-agent banner and flipped `AppShell.test.ts` to
assert its absence with every gate green. A test flipped from "X appears" to "X does not appear" is
not evidence that X should go.

Ask, in order: which spec line says this surface is retired? If none, this is a critical-level
finding whatever the diff's stated intent was. If one exists, is the diff removing exactly what
that line retires and no more?

### (c) A new suppression has to show its work

Any new `#[expect(...)]`, `eslint-disable`, `fallow-ignore-*`, `# shellcheck disable=` or
`# droast ignore=` is a standing decision to let a linter stay silent. Nothing mechanical tells
whether the finding was unfixable or merely inconvenient.

So demand the attempt: for a complexity or length rule, was the obvious extraction tried and what
broke? For `disallowed_methods`, is the call really the reviewed exception? For `min_ident_chars`,
why does the name have to be short? A suppression whose reason comment restates the rule instead of
explaining why the fix does not apply is a finding, and so is a suppression with no reason comment
at all.

### (d) Cross-file duplication

Before accepting a new helper, search for the one that already exists. Search by *behavior*, not by
the name the author chose — `crates/**` for Rust, `web/src/lib/` and `web/src/composables/` for the
frontend. Two implementations of the same rule drift apart, and the one the reviewer did not read
is the one that keeps the bug.

`npm --prefix web exec --no -- fallow dupes --changed-since <base>` surfaces the frontend half on
the changed set. Use it as evidence for a finding, not as the finding.

### (e) Docs and spec drift, for config and for the API

Two contracts in this repository are written down twice and can disagree silently:

- **Config.** A new or changed key in the controller's or the agent's `config` module needs its
  entry in `docs/features/configuration.md`, a validation clause that rejects bad values by name,
  and — if it is accepted but not enforced — a startup warning saying so. A key the code
  reads and the docs do not mention is a finding; so is a documented key nothing reads.
- **API.** A route or schema change needs `api/openapi.yaml` in the same commit and
  `make api-types` run. The parity tests catch a missing route; they do not catch a description
  that no longer matches the behavior, so read the spec prose against the handler.

### (f) A meta-test that can no longer fail

The tests in the `meta` crate (`meta/tests/`) guard claims the compiler cannot
check: the SDK boundary, the lint inheritance, the Dockerfile and toolchain pins, the workflows.
Try to make the guarded thing go wrong and see whether the test still notices. A test that passes
because its input is empty, its rule never ran, or its cached result was replayed after the file
it reads changed, is a false pass and a finding.

## Gates

Do not re-run the repository's gates (`make check` and the checks the Validation section of
`AGENTS.md` names, `make api-types`). The implementer is expected to run them and CI runs them
again, but do not assume either happened: report the verification evidence you actually have (under
adversarial-review-loop, `verification.txt` when supplied, which is the implementer's claim and not
proof; when invoked directly, the CI status or gate output in the PR or session) and what is
missing, such as an `api/openapi.yaml` change with no `make api-types` run that left no diff, or a
`.github/workflows/release.yaml` change, where a release dry run is the only end-to-end check, with
no dry run reported. Judge what is missing against `AGENTS.md`'s *Validation*: every changed path
owes the checks its row names. A failure in that evidence caused by the change is a confirmed
finding. Never say that a check you did not see passed, and a skipped test (`SKIP` in `-v` output)
is not a pass. Judge whether the change's tests prove it: a behavior change needs a test that fails
on the old code. When invoked directly, one focused test (`cargo test -p <crate> <name>`)
may be run to confirm a single suspected finding, never a full suite or gate. A candidate that is
neither reproduced nor traced end to end is dropped: a vague "consider" is not a finding.

## Report

Rank by severity, worst first. Nothing is more important than a genuine correctness or
IaC-safety break: those are normally **critical**. Skip pure formatting the linters
already catch unless it changes meaning or breaks a required gate. For each finding:

```text
<path>:<line> — <severity: critical | high | medium | low>: <one-line defect>
  Failure: <the concrete input/state → the wrong result or broken invariant>
  Fix: <the specific change>
```

Findings first, then open questions or assumptions, then a one-line verdict: **block**,
**approve with nits**, or **approve**, and one line: `Verification evidence: seen … / missing …`.
If you found nothing, state what you tried to break so the "no findings" is credible. Be blunt;
do not soften a real defect to be polite, and do not invent findings to look thorough.
