# Going public

The checklist for the day this repository stops being private. Today it is a solo repository with
no branch protection, no required checks and one contributor, and most of the guardrails run on one
laptop through pre-commit. None of that survives contact with a pull request from someone else.

Nothing here has been done yet, and **no CI workflow is added by this document** — it records what
has to be decided and built, and why, so the work is not reconstructed from memory under time
pressure.

---

## 1. Branch protection on `main`

Today `main` takes direct pushes and that is deliberate — one contributor, no branches, no pull
requests. The moment a fork can open one, direct push has to stop being the normal path:

- [ ] Require a pull request before merging.
- [ ] Require the CI checks below to pass, by name, and require branches to be up to date.
- [ ] Disallow force pushes and branch deletion.
- [ ] Decide whether the owner keeps a bypass. A bypass that exists is a bypass that gets used;
      an owner without one has to open a pull request against their own repository for every
      change, which is the cost of the guarantee.

## 2. CI runs the whole pre-commit set

`ci.yaml` runs a named subset through reviewdog: `check-merge-conflict`, `end-of-file-fixer`,
`trailing-whitespace`, `check-yaml`, `check-json`, `check-toml`, `check-added-large-files`,
`dclint`, `hadolint`, and the three `golangci-lint` hooks, plus `actionlint`, `markdownlint-cli2`,
`shellcheck` and `yamllint` in their own jobs. `frontend.yaml` covers lint, typecheck, test, build
and the generated OpenAPI types; `go-test.yaml` covers the unit tests.

Two generated-output hooks are already covered and need nothing: `api-types-generate` by
`frontend.yaml`'s OpenAPI-type drift step, and `sqlc-generate` by the `go-build` job's sqlc drift
step. Everything else is enforced **only** on a contributor's machine, by a hook they may not have
installed:

- [ ] `frontend-fallow` — the dead-code gate and its two baselines.
- [ ] `check-suppressions` — the suppression ratchet.
- [ ] `check-file-budgets` — the frontend line ceiling and per-file budgets.
- [ ] `check-package-map` — the `AGENTS.md` package map against `go list`.
- [ ] `checkmake` — Makefile lint. Cheap and unconditional; there is no reason it is not in the
      `pre-commit-hooks` job's list beyond nobody having added it.
- [ ] `prettier-yaml` — YAML formatting. Same. Note it rewrites files, so in CI it has to run in a
      check mode or fail on a dirty tree rather than silently fixing and passing.
- [ ] `conventional-pre-commit` — commit message shape, with `--force-scope`. It runs at
      `commit-msg`, so CI cannot simply run the hook: it has to check the pull request's commits,
      or its title if squash-merging is the rule. Decide which before the first outside pull
      request arrives with a message nobody agreed to.
- [ ] `audit-deps-go` and `audit-deps-web` — the dependency-change scans (§3). They are the
      slowest and the only ones that need the network, so a pull request that touches no
      dependency file should not pay for them; scope them in CI the way the hooks are scoped
      locally, to changes in `go.mod`, `go.sum` and `web/package*.json`.

A fork's pull request that trips none of these locally and trips all of them in review is the
failure mode; the checks belong in CI before the repository is public, not after the first one.

## 3. Scheduled security scanning

`make audit-deps` exists and is a deliberate local run (AGENTS.md, "Dependency vulnerabilities").
The commit hooks fire only when the dependency files change, so a CVE disclosed next week against a
dependency nobody touches is seen by nothing.

- [ ] **Run `make audit-deps` and triage every finding before the repository is made public.** This
      is the one-time gate, not a future job: whatever the scan reports on the day the repository
      opens is what the first reader sees. A finding with no fix available is fine if it is a
      recorded decision; an unread scan is not.
- [ ] `govulncheck` on a schedule — daily or weekly, over `./...`, pinned as the Makefile pins it.
- [ ] `npm audit --audit-level=high` for `web/` on the same schedule.
- [ ] CodeQL for Go and JavaScript/TypeScript, on a schedule and on pull requests. Free for public
      repositories, and the reason to wait until the repository is public.
- [ ] Decide where failures go. A scheduled job that fails into an inbox nobody reads is not a
      control; an issue opened automatically is.

Note the toolchain caveat that will otherwise produce a false alarm on day one: `govulncheck`
reports standard-library findings against the Go version the runner has installed, not against the
`go` directive, so the scheduled job has to pin the toolchain or expect a wall of findings that no
repository change can fix.

## 4. Nice to have: coverage reporting

Deliberately **not** done now — there is no coverage gate and no coverage number published, and
adding one to a repository with nobody to hold to it buys nothing.

- [ ] If it lands: report, do not gate, at first. A threshold picked from the current number is a
      threshold nobody chose.
- [ ] Prefer per-package visibility over a single percentage; the interesting question is which
      package is untested, not what the mean is.

## 5. Undecided: commit subject length

`conventional-pre-commit` enforces the type, scope and shape of a subject, and nothing enforces its
length. Whether to add a limit — and what it would be — is open.

- [ ] Decide: a hard limit (a linter), a convention in `AGENTS.md`, or nothing.
- [ ] If a limit: it applies to new commits only. The history is not being rewritten.

## 6. License check

The project is GPL-3.0-or-later (`LICENSE`), every source file carries the header, and nothing
verifies either claim mechanically.

- [ ] A header check, so a new file without the GPL header fails rather than being noticed in
      review.
- [ ] A dependency-license check. GPL-3.0 constrains what may be linked in, and a transitive
      dependency under an incompatible license is a problem that gets much more expensive after
      the first release.

## 7. Docker Hardened Images block fork builds

All three Dockerfiles build from `dhi.io/golang:1.26-alpine3.23-dev` and run on `dhi.io/static`.
Those are Docker Hardened Images, pulled from a **private** registry with credentials `release.yaml`
takes from the repository's configuration (`vars.DHI_USERNAME`, `secrets.DHI_TOKEN`).

A fork has no such secrets, so:

- [ ] A fork cannot build any image. `make docker-build`, `make go-test-image` and the release
      workflow all fail on a `docker pull` a contributor cannot authorize.
- [ ] Decide before going public which it is to be:
    - keep the hardened bases and document plainly that image builds are maintainer-only, so an
    outside contributor is not left debugging an authentication failure that is by design; or
    - offer a public base as an alternative build path, accepting that what a contributor builds is
    not byte-for-byte what is released; or
    - move to a public hardened base and give the guarantee up.
- [ ] Whichever is chosen, `test/image` has to keep working somewhere a contributor can run it, or
      stop being part of what a contributor is asked to run.

## 8. `ci.yaml` cannot simply be given a push trigger

Five of `ci.yaml`'s jobs — `actionlint`, `pre-commit-hooks`, `markdownlint`, `shellcheck` and
`yamllint` — pass `from-ref: ${{ github.event.pull_request.base.sha }}` and
`to-ref: ${{ github.event.pull_request.head.sha }}` to the reviewdog actions, and the workflow's
concurrency group reads `github.event.pull_request.head.label`. On a `push` event those fields are
empty: the reviewdog actions get an empty diff range, and the concurrency group collapses to the
fallback. The other jobs — `go-test`, `go-build` with its sqlc drift check, `compose-tool-pins` and
`frontend` — take no ref inputs and would run normally.

So **adding `push:` to `ci.yaml` gives a run in which all five reviewdog jobs quietly check
nothing** while the build and test jobs pass, which looks like a green run over `main` and is not
one. If checks on `main` are wanted (they are, once protection exists and the branch is what gets
released from):

- [ ] Give them a dedicated workflow that runs the hooks over the whole tree rather than over a
      diff range, and leave `ci.yaml` on `pull_request`.
- [ ] `go-test.yaml` and `frontend.yaml` are already reusable workflows called from both
      `ci.yaml` and the cache-warmup workflows — a push workflow can call the same ones, and
      should, rather than growing a second copy of the same jobs.
