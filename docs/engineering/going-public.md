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

Done. The `pre-commit-all` job in `ci.yaml` runs every hook over every file, on every pull request
and every push to `main`, and fails on any file a hook modified or created. It skips only the hooks
a dedicated job runs: `go-test-product` (`go-test`), `meta-tests` (`repo-gates`), `audit-deps-go`
and `audit-deps-web` (`audit`), `sqlc-generate` (`go-build`'s drift check), and
`api-types-generate`, `web-eslint`, `web-typecheck` and `web-test` (`web`). The reviewdog jobs stay
as pull request annotations; `ci-result` needs every job and is the one check to require.

- [ ] `conventional-pre-commit` runs at `commit-msg`; the `conventional-commits` job checks a pull
      request's commits, and squash merging is disabled, so a title never becomes a commit. Confirm
      that still holds once outside pull requests arrive.

## 3. Scheduled security scanning

`make audit-deps` is a deliberate local run (AGENTS.md, "Dependencies and dead code"), and the
`audit` job in `ci.yaml` runs the same Go and web scans on every pull request and every push to
`main`, so a CVE disclosed against a dependency nobody touches is seen by the next run. A quiet
week still sees nothing, which is what the schedule below is for.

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

The project is GPL-3.0-or-later (`LICENSE`), and every source file carries the header.

- [x] A header check, so a new file without the GPL header fails rather than being noticed in
      review: `scripts/check-license-headers.sh`, the `check-license-headers` hook (AGENTS.md,
      "Source files carry the licence header").
- [ ] The images' `org.opencontainers.image.licenses` label says `GPL-3.0-only`, while `LICENSE`
      and every header grant "or any later version". Decide which is meant and make them agree.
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

## 8. `ci.yaml` runs on push too

Done. `ci.yaml` runs on every push to `main` as well as on pull requests. The five reviewdog jobs
(`actionlint`, `pre-commit-hooks`, `markdownlint`, `shellcheck`, `yamllint`) need a pull request's
diff range, so they run on pull requests only, and on a push `pre-commit-all` runs the same hooks
over the whole tree instead. `ci-result` accepts those jobs, and `conventional-commits`, as skipped
off pull requests and nothing else.

## 9. Re-enable the workflows disabled while private

**GitHub CI stays off until the repository is public.** That is the maintainer's rule: the
repository is private, with few Actions minutes, so nothing is enabled, dispatched or triggered
before then, and the local gates (`make check`, `make verify`, the strict `meta-tests` commit hook
in place of `repo-gates`) are the check meanwhile. Turning CI on is therefore a going-public step,
and the steps below run in that order.

Today `gh workflow list --all` shows `CI`, `Integration tests`, `Scheduled scan`,
`Go Cache Warm-up`, `Web Cache Warm-up` and `Pre-commit Cache Warm-up` as `disabled_manually`.
`Release runhold` is dispatch-only and has never been dispatched; `Go unit tests` and `Web checks`
are reusable workflows that only `ci.yaml` and the warm-ups call. No release can run in that state:
`release.yaml` runs no tests itself, and its `ci-green` job requires, on the push of the commit it
releases (`require-ci-green`):

- `ci.yaml`'s `ci-result`, which needs every other `CI` job: `pre-commit-all`, the reviewdog jobs
  (`actionlint`, `pre-commit-hooks`, `markdownlint`, `shellcheck`, `yamllint`),
  `conventional-commits`, `repo-gates`, `go-test` and `go-build` (until M7 phase 1), `rust`,
  `credentials`, `image`, `compose-tool-pins`, `pinned-bases`, `web` and `audit`;
- `integration.yaml`'s `integration` (the Go suite) and `rust-integration-matrix` (the Rust suite
  on all four cells of the port matrix).

`release.yaml` itself has four jobs, `guard`, `ci-green`, `audit` and `release`, with the image
packaging in `scripts/release-images.sh` ([release.md](../release.md)).

The release flow has only been rehearsed, with `make release-rehearsal` between local registries.
The steps that rehearsal records as **unverified** first run for real once the repository is public
and CI is on: GitHub's attestations (`attest-build-provenance` and `gh attestation verify`, which
need the Actions OIDC token), keyless cosign signing under the release workflow's identity, the
push of the Git tag to `origin` and the remote tag lookups, GHCR's answers, and the release job's
toolchain record and recover, binary attestations, release assets and pointers.

- [ ] Do [release.md's one-time setup](../release.md#one-time-setup): the `release` environment,
      the `DHI_TOKEN` secrets (environment, repository and Dependabot), the rulesets in
      gh-leinardi-iac with `ci-result`, `integration` and `rust-integration-matrix` as the
      required checks, and the scheduled scan's weekly schedule.
- [ ] `gh workflow enable` `CI`, `Integration tests` and the three warm-ups, then `Scheduled scan`
      once there is a release to scan, and confirm that a push to `main` runs `ci-result`,
      `integration` and `rust-integration-matrix` green.
- [ ] Dry-run the release (`dry_run: true`), whose CI gate has never run, then check each step the
      rehearsal marked unverified on the first real dispatch.
- [ ] Revisit the per-push cost: `compose-tool-pins` builds both architectures on every push with
      no path filter, the `image` job builds and tests three images on two platforms,
      `rust-integration-matrix` runs four cells, `audit` repeats a network scan a schedule could
      run, and on a push to `main` the warm-ups run `go-test` and `web` a second time.
