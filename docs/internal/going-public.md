# Going public

The checklist for the day this repository stops being private. Today it is a solo repository with
no branch protection, no required checks and one contributor, and most of the guardrails run on one
laptop through pre-commit. None of that survives contact with a pull request from someone else.

The repository is public, and v0.1.0 was released on 2026-12-06. What is still open below is
follow-up work, not a gate on going public. **No CI workflow is added by this document**: it records
what had to be decided and built, and why, so the work is not reconstructed from memory under time
pressure.

---

## 1. Branch protection on `main`

Today `main` takes direct pushes and that is deliberate — one contributor, no branches, no pull
requests. The moment a fork can open one, direct push has to stop being the normal path:

- [x] Require a pull request before merging.
- [x] Require the CI checks below to pass, by name, and require branches to be up to date.
- [x] Disallow force pushes and branch deletion.
- [x] Decide whether the owner keeps a bypass. A bypass that exists is a bypass that gets used;
      an owner without one has to open a pull request against their own repository for every
      change, which is the cost of the guarantee. Decided 2026-12-04: the admin role bypasses in
      `pull_request` mode only, so even the owner's changes go through a pull request.

The "Protect default branch" ruleset in gh-leinardi-iac holds all four: a pull request with one
approval, the required checks `ci-result` and `integration` with up-to-date branches, and no
force pushes or deletion.

## 2. CI runs the whole pre-commit set

Done. The `pre-commit-all` job in `ci.yaml` runs every hook over every file, on every pull request
and every push to `main`, and fails on any file a hook modified or created. It skips only the hooks
a dedicated job runs: `cargo-test`, `cargo-deny-shipped` and `sqlx-prepare-check` (`rust`),
`rust-meta-tests` (`repo-gates`), `audit-deps-web` and `cargo-deny` (`audit`, with the licences, bans
and sources in `rust`), and
`api-types-generate`, `web-eslint`, `web-typecheck` and `web-test` (`web`). The reviewdog jobs stay
as pull request annotations; `ci-result` needs every job and is the one check of `ci.yaml` to require.

- [ ] `conventional-pre-commit` runs at `commit-msg`; the `conventional-commits` job checks a pull
      request's commits, and squash merging is disabled, so a title never becomes a commit. Confirm
      that still holds once outside pull requests arrive.

## 3. Scheduled security scanning

`make audit-deps` is a deliberate local run (AGENTS.md, "Dependencies and dead code"), and the
`audit` job in `ci.yaml` runs the same Rust and web scans on every pull request that changes the
dependencies ([path filters](release.md#path-filters)). A CVE disclosed against a dependency nobody
touches is what the schedule below is for.

- [x] **Run `make audit-deps` and triage every finding before the repository is made public.** This
      is the one-time gate, not a future job: whatever the scan reports on the day the repository
      opens is what the first reader sees. A finding with no fix available is fine if it is a
      recorded decision; an unread scan is not. Run 2026-12-04: one yanked crate,
      `pin-project-lite` 0.2.17, updated to 0.2.19; npm audit found nothing.
- [x] cargo-deny's advisories (`make rust-deny`) on a schedule — daily or weekly, over the
      workspace, at the version the workflows pin. Daily, in `Scheduled scan`'s `dependencies`
      job.
- [x] `npm audit --audit-level=high` for `web/` on the same schedule, in the same job.
- [x] CodeQL for Rust and JavaScript/TypeScript, on a schedule and on pull requests. Free for public
      repositories, and the reason to wait until the repository is public. Decided 2026-12-04: no
      CodeQL for now; the scheduled scan is the only scan.
- [x] Decide where failures go. A scheduled job that fails into an inbox nobody reads is not a
      control; an issue opened automatically is. Decided 2026-12-04: no automatic issue; a failed
      run notifies the maintainer by email.

Note the coverage caveat that will otherwise hide a finding: cargo-deny leaves the workspace
members' dev-dependencies out of its graph, so an advisory against a crate only the tests, `meta` or
`testenv` use is not reported
([`health-audit.md`](health-audit.md#1-run-make-audit-deps-and-triage-what-it-finds)).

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
      review: `.license-headers.conf`, the `check-license-headers` hook (AGENTS.md,
      "Source files carry the licence header").
- [x] The images' `org.opencontainers.image.licenses` label said `GPL-3.0-only`, while `LICENSE`
      and every header grant "or any later version". Decided 2026-12-04: GPL-3.0-or-later, and the
      label now says so (`scripts/image-test.sh` checks it).
- [ ] A dependency-license check. GPL-3.0 constrains what may be linked in, and a transitive
      dependency under an incompatible license is a problem that gets much more expensive after
      the first release.

## 7. Docker Hardened Images block fork builds

The three Dockerfiles (`deployments/docker/{controller,agent,agent-compose}.Dockerfile`) build on
Docker Hardened Images, pulled from a **private** registry:

- `dhi.io/rust` (`1.98.1-debian13-dev`), the build stage of all three, and the controller's
  `/data` stage, which the `prebuilt` target uses too;
- `dhi.io/node` (`24-alpine3.23-dev`), the controller's web stage, which only the `runtime`
  target (a build in Docker, `make docker-build`) reaches;
- `dhi.io/static` (`20250419`), the `base` every shipped image runs on.

`ci.yaml` (the `credentials` and `image` jobs), `scheduled-scan.yaml` (the `ignorefile` job) and
`release.yaml` (the release job) log in to `dhi.io` with the user name `leinardi`, written in the
workflows, and `secrets.DHI_TOKEN`; no workflow reads a `DHI_USERNAME` variable any more
([release.md's one-time setup](release.md#one-time-setup) says to remove it). Dependabot reads its
own `DHI_TOKEN`.

A fork has no such secret, so:

- [x] A fork cannot build any image. `make docker-build`, `make image-build-test` and the release
      workflow all fail on a pull a contributor cannot authorize, and CI's `image` job is skipped
      on a fork pull request, which `ci-result` fails with the reason
      ([release.md](release.md#fork-pull-requests)).
- [x] Decide before going public which it is to be. Decided 2026-12-04: keep the hardened bases,
      and [CONTRIBUTING.md](../../CONTRIBUTING.md#container-images) says image builds are
      maintainer-only. A fork's pull request that changes only documentation or the web UI skips
      the image job ([path filters](release.md#path-filters)) and merges as it is. The options
      were:
  - keep the hardened bases and document plainly that image builds are maintainer-only, so an
    outside contributor is not left debugging an authentication failure that is by design; or
  - offer a public base as an alternative build path, accepting that what a contributor builds is
    not byte-for-byte what is released; or
  - move to a public hardened base and give the guarantee up.
- [x] Whichever is chosen, the image tiers (`scripts/image-test.sh`, `make image-build-test`,
      `make image-source-check` and `make image-test-controls`) have to keep working somewhere a
      contributor can run them, or stop being part of what a contributor is asked to run. They
      stopped: CONTRIBUTING lists them as maintainer-only. The controller's full tier also needs
      `cargo` (testenv's identity check) and anonymous pulls from `ghcr.io` (the trust-roots
      container).

## 8. `ci.yaml` runs on push too

Done. `ci.yaml` runs on every push to `main` as well as on pull requests. The five reviewdog jobs
(`actionlint`, `pre-commit-hooks`, `markdownlint`, `shellcheck`, `yamllint`) need a pull request's
diff range, so they run on pull requests only, and on a push `pre-commit-all` runs the same hooks
over the whole tree instead. `ci-result` accepts those jobs, and `conventional-commits`, as skipped
off pull requests and nothing else.

## 9. Re-enable the workflows disabled while private

**GitHub CI stays off until the repository is public.** That is the maintainer's rule: the
repository is private, with few Actions minutes, so nothing is enabled, dispatched or triggered
before then, and the local gates (`make check`, `make verify`, the `rust-meta-tests` commit hook
in place of `repo-gates`) are the check meanwhile. Turning CI on is therefore a going-public step,
and the steps below run in that order.

The workflows after the cutover (M7), by name, file and jobs:

| Workflow | File | Jobs |
| --- | --- | --- |
| `CI` | `ci.yaml` | `pre-commit-all`, the reviewdog jobs (`actionlint`, `pre-commit-hooks`, `markdownlint`, `shellcheck`, `yamllint`), `conventional-commits`, `repo-gates`, `rust`, `credentials`, `image`, `compose-tool-pins`, `pinned-bases`, `web`, `audit` and `ci-result` |
| `Integration tests` | `integration.yaml` | `changes`, `suite` (the black-box suite, `make rust-test-integration`, in shards) and `integration` (its verdict) |
| `Release runhold` | `release.yaml` | `guard`, `ci-green`, `audit`, `build` and `release`, dispatch-only |
| `Scheduled scan` | `scheduled-scan.yaml` | `image`, `ignorefile` and `dependencies`, dispatch-only while private |
| `AI review` | `ai-review.yaml` | `review` and `resolve`, the pull request reviewer (added after the cutover) |
| `Web checks` | `web.yaml` | `web`, a reusable workflow that `ci.yaml` and the web warm-up call |
| `Web Cache Warm-up` | `web-cache-warmup.yaml` | `web` and `prune` |
| `Pre-commit Cache Warm-up` | `pre-commit-warmup.yaml` | `warm-pre-commit-cache` |

The cutover deleted `go-test.yaml` (`Go unit tests`) and `go-cache-warmup.yaml`
(`Go Cache Warm-up`), and renamed `integration.yaml`'s one job from `rust-integration-matrix` to
`integration` (the Go suite's job of that name went with the Go code).

**What GitHub shows is not that table yet**
([finding 247](history/rust-port.md#findings-during-the-port)). On 2026-11-26 `gh workflow list --all`
showed `Go unit tests`, `Release runhold`, `Web checks`, `Dependabot Updates` and
`Dependency Graph` active, and `CI`, `Go Cache Warm-up`, `Integration tests`,
`Pre-commit Cache Warm-up`, `Scheduled scan` and `Web Cache Warm-up` as `disabled_manually`.
The deleted workflows still show there: `Go unit tests` (`go-test.yaml`, deleted in the cutover
and still active) and `Go Cache Warm-up` (`go-cache-warmup.yaml`).

- [x] **The maintainer disables `Go unit tests`, `Release runhold` and `Web checks` by hand while
      the repository is private.** No agent run may change a workflow's state. Disable
      `Go unit tests` even though its file is gone, since GitHub still lists it as active, and
      check after the cutover is pushed that neither deleted workflow can run. Overtaken by going
      public: on 2026-12-06 `gh workflow list --all` no longer lists either deleted workflow.

No release can run in that state: `release.yaml` runs no tests itself, and its `ci-green` job
requires, on the push of the commit it releases (`require-ci-green`), `ci.yaml`'s `ci-result`,
which needs every other `CI` job, and `integration.yaml`'s `integration` job.

The release flow has only been rehearsed, with `make release-rehearsal` between local registries.
The steps that rehearsal records as **unverified** first run for real once the repository is public
and CI is on: GitHub's attestations (`attest-build-provenance` and `gh attestation verify`, which
need the Actions OIDC token), keyless cosign signing under the release workflow's identity, the push
of the Git tag to `origin` and the remote tag lookups, GHCR's answers, the `build` job's toolchain
record and recover, and the release job's binary attestations, release assets and pointers.

- [x] Do [release.md's one-time setup](release.md#one-time-setup): the `release` environment,
      the `DHI_TOKEN` secrets (repository and Dependabot), the removal of the stale
      `DHI_USERNAME` variable, and the scheduled scan's weekly schedule.
- [x] **The `gh-leinardi-iac` pull request** for this repository's rulesets: the default-branch
      ruleset requires exactly `ci-result` and `integration`
      (`default_branch_required_checks = ["ci-result", "integration"]`). The three checks the
      maintainer chose in M6 (`ci-result`, `integration` and `rust-integration-matrix`) became
      two at the cutover: `rust-integration-matrix` is now the job named `integration`, so a ruleset
      still naming it would wait forever for a check that never reports.
- [x] Recheck the `.trivyignore.yaml` entry before the first scan: `CVE-2026-78661` expires on
      **2027-01-31** (the move to compose-bin v5.8.1 fixed the other two). An expired entry fails
      `trivy-gate` in the release and the scheduled scan; renew one only with its statement still
      true, or remove it once the base is fixed. Rechecked 2026-12-06: compose v5.8.1 is still the
      newest release, so the statement holds.
- [x] `gh workflow enable` `CI`, `Integration tests` and the two warm-ups, then `Scheduled scan`
      once there is a release to scan, and confirm that a push to `main` runs `ci-result` and
      `integration` green, and that a pull request reports exactly those two required checks.
- [x] Dry-run the release (`dry_run: true`), whose CI gate has never run, then check each step the
      rehearsal marked unverified on the first real dispatch. The first dry run failed at signing:
      cosign v3 refuses `--tlog-upload=false` next to its default signing config, fixed in #75;
      the second passed.
- [x] **On the first real dispatch, prove what the rehearsal could not**
      ([finding 236](history/rust-port.md#findings-during-the-port), M7 decision 9), and record each
      in the release's notes or a finding:
  - **cosign v3 keyless:** the release signs with cosign v3 under the workflow's OIDC identity and
    stores a Sigstore bundle as an OCI 1.1 referrer; the rehearsal signed with the installed
    cosign v2.6.1 and a throwaway key without a transparency log. Verify each published image with
    `cosign verify` against the workflow's identity and issuer. v0.1.0 (2026-12-06): all three
    images verify against `release.yaml@refs/heads/main` and the Actions issuer, and their
    provenance and all four binaries' pass `gh attestation verify`. A cosign v2.6 client needs
    `--new-bundle-format`, as SECURITY.md says.
  - **The latest Trivy:** `trivy-gate` installs the latest release, where the rehearsal scanned
    with the installed 0.52.2. Read the gate's findings on the first run, and check that the
    `.trivyignore.yaml` entries still match. v0.1.0: the gate passed on all six platform images
    with the ignore file applied. Without it, a scan of the published agent-compose image
    (2026-12-06) still reports `CVE-2026-78661` (HIGH) in the Compose plugin's x/net v0.60.0, so
    the entry matches and is still needed until compose-bin ships x/net v0.62.0.
  - **GHCR's absent-tag answers:** `scripts/release-images.sh` reads only `manifest unknown` and
    `name unknown` as "absent", and fails closed on anything else. The first fresh release, with
    no package yet, is the proof; if GHCR answers otherwise, the run fails before publishing, and
    the answer is recorded. v0.1.0: the run decided the fresh mode ("Images present: 0 of 3")
    and published, so GHCR answered as expected.
- [x] Revisit the per-push cost: `compose-tool-pins` builds both architectures on every push with
      no path filter, the `image` job builds and tests three images on two platforms,
      `integration` runs the whole suite on every push and pull request, `audit` repeats a network
      scan a schedule could run, and on a push to `main` the web warm-up runs `web` a second time.
      Decided 2026-12-04: a pull request that changes only documentation or the web UI skips
      `image`, `compose-tool-pins` and the integration suite
      ([path filters](release.md#path-filters)); a push to `main` still runs everything, since
      the release gates on it. The rest stays as it is. Since 2026-12-17 a documentation-only pull
      request skips `rust` and `web` too, and `audit` runs only where the dependencies change.
