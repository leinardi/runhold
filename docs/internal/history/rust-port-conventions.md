# Rust port: conventions to match

> **Status:** Historical: the conventions the Rust port had to match, written before the port, which
> finished on 2026-11-27. The current Rust layout is docs/features/technical-stack/rust.md.

Runhold was ported from Go to Rust (the cutover is M7 of [the port record](rust-port.md)). The
other leinardi Rust projects share one layout, one CI shape and one release shape, and the port
landed on the same ones rather than inventing new ones. This page lists what "the same" means and
where each piece was copied from, and it is the checklist a later change to the layout, CI or
release is held to.

It is a checklist, not a design: the port's own design decisions, and the record of which file was
adapted from where, are in [`docs/internal/history/rust-port.md`](rust-port.md) (see [Provenance](#provenance)).

## Reference repositories

Copy from these, in this order of preference, and adapt:

| Repository | Why it is the reference |
| --- | --- |
| `leinardi/swarm-scheduler-exporter` (SSE) | The most complete single-binary service: the workspace, the meta crate, CI with an `image` job, the lean release, an `integration.yaml` the release also gates on |
| `leinardi/swarm-device-access` (SDA) | A Go project already ported to Rust: its `docs/rust-port.md` (design decisions, reuse ledger with source revisions, intended differences, Go fixtures) is the model for this port's record |
| `leinardi/bitgauge` | A Rust service that also ships web assets built once: the model for the console's build and its place in the image |
| `leinardi/awtrix-controller`, `leinardi/swarm-rootless-docker` | Smaller variants of the same release; swarm-rootless-docker for a floating upstream base |
| `leinardi/rust-common` | The shared crates; anything two projects need goes there, not into a copy |
| `leinardi/gh-composite-actions`, `leinardi/gh-reusable-workflows` | Every shared CI and release step; never a repository-local copy of one |

## Workspace and code

- One Cargo workspace: the product crates, `meta` (repository tests) and `testenv` (integration
  harness), every member opting into the root `[workspace.lints]` (`[lints] workspace = true`).
- `rust-toolchain.toml` pins an exact release (`1.98.1`, not `stable` or `1.98`), with the targets
  the static builds need; Cargo's `rust-version` is that line; the image's `dhi.io/rust` tag and
  `ARG RUST_VERSION` are the same release (`meta/tests/toolchain.rs` checks all of them, with a
  patch-only negative control).
- `clippy.toml`, `rustfmt.toml` and `deny.toml` start from SSE's. `unsafe_code = "forbid"` unless a
  module truly needs it; then `deny` plus an allowlist meta-test, as SDA does for its BPF module.
- Shared crates from rust-common, pinned by tag: `service-kit` (runtime, signals, shutdown budget,
  HTTP server, build stamps), `tracing-setup` (logging), `clock` (an injected clock, never the wall
  clock directly), `docker-client` (the Engine API), `repo-meta` and `testenv-core` (the meta and
  integration crates). Something two projects would need goes to rust-common first.
- Build stamps (version, commit, date) come from the make fragment's `<PREFIX>_*` variables through
  `service-kit`'s `buildinfo!`.

## The multi-crate variant

SSE, SDA and BitGauge are one product crate each. Runhold has two binaries over four product
crates, so it takes the same layout in its multi-crate form:

- **A virtual workspace.** The root `Cargo.toml` has no package: `crates/runhold-protocol` and
  `crates/runhold-docker` (libraries), `crates/runhold-agent` and `crates/runhold-controller` (the
  two binaries, `agent` and `controller`), and the test crates `contract`, `meta` and `testenv`.
  Every member takes the root `[workspace.lints]`.
- **One `clippy.toml` per product crate, and none at the root.** clippy reads the file nearest to
  each crate's manifest, so each product crate carries its own bans (the wall clock, file writes,
  process spawn, and in `runhold-docker` every Docker mutation), and the test crates carry none.
  `meta/tests/lint_inheritance.rs` checks each file holds its required bans, with a scratch-crate
  negative control.
- **One `deny-shipped-<crate>.toml` per product crate** beside the workspace `deny.toml`:
  `deny-shipped-protocol.toml`, `deny-shipped-docker.toml`, `deny-shipped-agent.toml` and
  `deny-shipped-controller.toml`. Each holds that crate's "must not link" list (the Docker SDK
  outside `runhold-docker`, the test crates everywhere) and is run against that crate's graph
  alone, `cargo deny --manifest-path crates/runhold-<crate>/Cargo.toml --config
  deny-shipped-<crate>.toml check bans`: cargo-deny implies `--workspace` only for a virtual
  manifest, so a member's manifest roots the graph at that crate. The Makefile lists the pairs in
  `RUST_DENY_SHIPPED` (`<manifest>:<config>`), and make-common's `rust-deny-shipped` runs one check
  per pair; the `cargo-deny-shipped` hook runs it on a manifest or deny file change. A single-crate
  project keeps one `deny-shipped.toml`.
- **Every binary in one release.** `RUST_RELEASE_BINS` and `RUST_DIST_BINS` name both binaries,
  so `make rust-release-dist` builds and checksums every binary on every shipped platform, and
  `make build` stamps both into `dist/`.

## Make

- Shared snippets come from `leinardi/make-common` and are never edited by hand (`rust.mk`,
  `docker.mk`, `help.mk`, `pre-commit.mk`, …, refreshed with `make mk-common-update`); the
  project-local ones live in `.mk/` and are listed in `MK_LOCAL_FILES`.
- `make verify` (build, fmt check, clippy `-D warnings`, tests, rustdoc), `make check` (pre-commit on
  every file), `make rust-deny` (cargo-deny).
- One make target builds the release binaries, static (musl, with cargo-zigbuild), for every shipped
  platform, and is the target CI and the release both run (SSE's `.mk/dist.mk` `dist-static`, or
  SDA's `.mk/rust-release.mk`). Binaries are named `dist/<binary>-linux-<arch>`, with a
  `checksums.txt`.
- `.mk/image.mk`: `image-build-prebuilt` (the image from those binaries) and `image-test`
  (`scripts/image-test.sh`, below).

## Images

- Each Dockerfile has a build stage (`dhi.io/rust`, cross-compiling with cargo-zigbuild, every
  download checked against a sha256), a shared `base` stage, a `prebuilt` target that COPYs the
  release binary unchanged from a `dist` build context, and the default `runtime` target that
  compiles in Docker for local development. The image binary is byte-identical to the released one.
- Bases: dhi.io images by an explicit tag only, never `latest` and deliberately not by digest
  (dhi.io rebuilds too often); every other base and the `# syntax` frontend by digest. CI and the
  release run gh-composite-actions `check-pinned-bases` with `tag-only-images: dhi.io`.
- `meta/tests/dockerfiles.rs` pins the stage list, the base pins, the user, the entrypoint, the
  health check and the labels, each rule with a negative control. droast lints the Dockerfiles.
- `scripts/image-test.sh` tests one built image in three tiers: `smoke` (the release's: platform,
  binary sha256 equal to `dist/`, startup), `reduced` (CI's arm64 under QEMU: plus ELF arch, static,
  mode and owner, image config) and `full` (CI's amd64: plus the service's behaviour). Runhold has
  three images and two binaries: every image gets its tiers, and the web assets are checked present.

## CI (`ci.yaml`)

- Jobs: `pre-commit-all`, `rust`, `image`, `conventional-commits` (pull requests only), the
  reviewdog annotation jobs, and `ci-result`, which needs every other job and is the one required
  check. A new job joins `ci-result`'s `needs`, not the ruleset.
- `image` builds the release binaries with the release's make target, the `prebuilt` image for every
  shipped platform and image, and runs the full tier on amd64 and the reduced tier on arm64.
- Conventions: `permissions: contents: read` at the top, `persist-credentials: false`,
  `timeout-minutes` on every job, concurrency that cancels only pull requests
  (`cancel-in-progress: ${{ github.event_name == 'pull_request' }}`), rust-cache saved on `main`
  only, every action pinned to a full SHA with its `# vX.Y.Z` comment, workflow files `.yaml`.
- Integration suites that need their own workflow (a real Swarm, privileged containers) stay in
  `integration.yaml`; the release gates on it as well.

## Release (`release.yaml`)

The lean release: build once, gate on CI instead of re-running it.

1. `guard`: the default branch only, the version from gh-composite-actions `release-version` (svu
   over Conventional Commits).
2. `ci-green`: `require-ci-green` on the exact commit's push run, `ci-result` of `ci.yaml` and the
   integration job of `integration.yaml`. No clippy or test suite runs in the release.
3. `audit` (cargo-deny): needs nothing and nothing needs it, so it runs alongside the build; the
   release job waits for it with `require-job-success` right before its first publishing step.
   Recoveries use "Re-run all jobs".
4. The release job: `release-mode` (fresh, reuse or recover, per binary and platform),
   `toolchain-record` / `toolchain-recover` (the toolchain is recorded in the tag annotation), the
   binaries built once, the image from them (`prebuilt`), the smoke tier and `trivy-gate` per
   platform, each platform's resolved dhi.io base digest read from the build provenance into the
   release notes, then the tag, GHCR by digest (`skopeo copy --all --preserve-digests`),
   attestations, cosign, the binary assets and `binary-attestation-status`.
5. `environment: release` on every job holding write or id-token.

Trivy is never pinned: `trivy-gate` installs the latest release. Findings: ignore-unfixed, plus
reviewed entries in `.trivyignore.yaml` (purl- or path-scoped, with a statement and an
`expired_at`). No `baseline-image` (that exception belongs to swarm-rootless-docker's base rebuilds).
`scheduled-scan.yaml` scans the published images: weekly on a public repository, dispatch-only while
this one is private.

## Dependabot

Monthly for every ecosystem (github-actions, pre-commit, docker, cargo, and npm for the web
console), with the shared key order, groups, labels and cooldown (copy SSE's
`.github/dependabot.yml`). Docker entries ship base tag bumps as `fix(deps)`. The build stage's
`rust` image is ignored: its tag, `ARG RUST_VERSION`, the musl standard libraries' sha256s and
`rust-toolchain.toml` are bumped together, by hand. dhi.io needs the Dependabot secret `DHI_TOKEN`.

## Repository files

- Issue and PR templates on template-default's baseline, the slots filled for the Rust project (the
  version command, the environment block); the PR template keeps the Conventional Commits and the
  validation-matrix items.
- `AGENTS.md` with the layout, the conventions and the validation matrix; `CONTRIBUTING.md` with
  setup, commit rules and releasing; `docs/release.md` with the release contract, "What CI proves"
  and the recovery procedures (SSE's is the template).
- `.serena/project.yml` and `.serena/.gitignore` tracked.
- `.agents/skills/adversarial-review` with the project's invariants and the release's.

## Provenance

Every file adapted from another repository carries a header line below its GPL-3.0-or-later header,
`Adapted from <repo>/<path> at <commit>, originally <licence>, Copyright (c) <year> Roberto
Leinardi.`, with the source's own licence and year: BitGauge is GPL-3.0-or-later, SDA Apache-2.0,
SSE and awtrix-controller MIT. The copyright holder may relicense their own code under
GPL-3.0-or-later; the line keeps the origin and the original licence visible. Only code the
maintainer wrote is adapted (SDA's NVIDIA-derived cgroup files are not sources), and rust-common is
a dependency, never copied, so it needs no line. Each adapted file also gets a row in the reuse
ledger of `docs/rust-port.md` (source path and revision, tests that came along, mode, the
adaptation). Taking a later upstream revision means updating that row. SDA's `docs/rust-port.md`
shows the format.
