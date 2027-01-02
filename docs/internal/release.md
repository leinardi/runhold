# Release

How a Runhold release is versioned, built and published, what to do when one fails halfway, and what
has to be set up by hand for all of it to hold. The pipeline is
[`.github/workflows/release.yaml`](../../.github/workflows/release.yaml), built from the shared actions
of [gh-composite-actions](https://github.com/leinardi/gh-composite-actions) (`release-version`,
`require-ci-green`, `require-job-success`, `toolchain-record`, `toolchain-recover`,
`check-pinned-bases`, `binary-attestation-status`), with every image packaging step in one script,
[`scripts/release-images.sh`](../../scripts/release-images.sh); this page is why it is shaped that way.
It is adapted from swarm-scheduler-exporter's release doc, extended to three images and two
binaries.

The first release, v0.1.0, was published on 2026-12-06, once the repository was public: the release
job runs in a protected `release` environment and attests its artifacts, and on a private repository
of a GitHub Free account neither is available. What that first run proved, beyond the local
[rehearsal](#the-rehearsal), is recorded in
[going public](going-public.md#9-re-enable-the-workflows-disabled-while-private). On a new fork or
a new home for the repository, do the [one-time setup](#one-time-setup) before the first dispatch,
dry runs included.

## What a release produces

- Four static binaries, `controller-linux-amd64`, `controller-linux-arm64`, `agent-linux-amd64` and
  `agent-linux-arm64`, cross-compiled for the `x86_64-unknown-linux-musl` and
  `aarch64-unknown-linux-musl` targets by `make rust-release-binaries` (`cargo zigbuild --release
  --locked`), with the build paths remapped and the version compiled in (`RUNHOLD_VERSION`, which
  `--version` prints as `<binary> <version>`), plus `checksums.txt` over all four. The controller
  binary embeds the web UI, built with `make web-build` just before it. All five files are attached
  to the GitHub release, and each binary has a
  [build provenance attestation](https://docs.github.com/actions/security-guides/using-artifact-attestations)
  from the release workflow.
- Three multi-arch (`linux/amd64`, `linux/arm64`) images, `ghcr.io/leinardi/runhold-controller`,
  `runhold-agent` and `runhold-agent-compose`, each tagged `:<version>` and built from its
  Dockerfile's `prebuilt` target in `deployments/docker/`: **each platform's image binary is
  that platform's release binary, byte for byte**. Their OCI labels carry the version, the commit
  and the commit date. Each carries an SBOM and `mode=max` BuildKit provenance in its index, a build
  provenance attestation and a keyless [cosign](https://docs.sigstore.dev/) signature made with the
  release workflow's own OIDC identity. Before the version was tagged, CI had passed on the commit
  (the full image tier on amd64 and the reduced one on arm64, [What CI proves](#what-ci-proves)),
  and every platform image of every index, six in all, passed the release's smoke tier and a
  [Trivy](https://trivy.dev/) scan with no fixable `HIGH` or `CRITICAL` vulnerability outside
  [`.trivyignore.yaml`](../../.trivyignore.yaml) ([The scan gate](#the-scan-gate)).
- The moving image tags `:<major>` and `:latest` on all three images, and the GitHub "Latest"
  release marker, when the version is the highest released one.
- A GitHub release whose notes name the Rust and Node toolchains the binaries and the SPA were built
  with, followed by notes generated from the merged pull requests.

[SECURITY.md](../../SECURITY.md#verifying-a-release) shows how to verify an image or a binary. The
workflow signs with cosign v3, which stores the signature as a Sigstore bundle in an OCI 1.1
referring artifact, so verifying it needs cosign v3, or v2.6 or later with `--new-bundle-format`.

The images' `runtime` target, the Dockerfiles' default, builds the SPA and the binary inside Docker
for a local build. The release never ships it, and nothing claims that it equals `dist/`: only the
`prebuilt` image is held to `dist/`, continuously, by the image tests' smoke tier. The `runtime`
target's one continuous check is the controller's `make image-source-check`
(`scripts/image-test.sh --source-build`), which holds the runtime binary to its own
`--target build` export.

## How to release

Run the **Release runhold** workflow from the Actions tab (or `gh workflow run release.yaml`) on
`main`. It takes two inputs:

- `version`: optional, `X.Y.Z` or `vX.Y.Z`. Left empty, the version is derived from the commits
  since the last release (see [Versioning](#versioning)). The first release needs it, since there is
  no tag to derive from. Give it explicitly to force a version, or to recover a failed run with a
  fresh dispatch (see [Recovering a failed publish](#recovering-a-failed-publish)).
- `dry_run`: boolean, default `false`. See [Dry runs](#dry-runs).

Dispatch it once CI and the integration suites have run on the commit's push to `main`: the
`ci-green` job waits for each run, and fails if one did not pass
([What CI proves](#what-ci-proves)).

**One release runs at a time.** The workflow takes a `release` concurrency group with
`cancel-in-progress: false`, so a second dispatch queues behind the first rather than racing it. Two
runs in flight together would each check their version against the same latest tag, both pass, and
then publish in whatever order they finished.

There is no automatic release: the workflow runs only on `workflow_dispatch`, so a merged
Dependabot pull request waits for a dispatch like any other commit (see [Dependabot](#dependabot)).

## Versioning

Semantic versioning, derived from
[Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) by
[`svu`](https://github.com/caarlos0/svu), as [AGENTS.md](../../AGENTS.md#commit-messages) describes:

- `feat` is a minor;
- `fix` is a patch;
- `!` before the colon, or a `BREAKING CHANGE:` footer, is a major. Before `1.0.0`, `svu` turns a
  breaking change into `1.0.0` straight away: while Runhold is on `0.x`, release a breaking change
  with an explicit version if it should stay on `0.x`.

Everything else (`build`, `chore`, `ci`, `docs`, `perf`, `refactor`, `revert`, `style`, `test`)
bumps nothing, so a performance improvement, refactor or revert that users should receive is
committed as a `fix` (or `feat`); `perf`, `refactor`, `style` and `revert` are for changes
deliberately not meant to trigger a release. When no commit since the last release is a `feat`, a
`fix` or a breaking change, a run with no version **fails** with "nothing to bump"; re-run it with
an explicit version to force one. Dependabot's commit prefixes are listed under
[Dependabot](#dependabot): its updates of what ships are `fix(deps)`, so one of them alone is
enough for a patch release.

Whether derived or typed, the version must be **higher than every version already released**. Tags
are immutable once the repository is public, so publishing a `v1.9.9` after `v1.10.0` would create a
permanent lower tag. The only version a run may reuse is the one it is recovering, which is exactly
this version already sitting on `HEAD`. A branch whose history does not contain the highest release
derives from an older base and so fails that check; the failure names the out-of-history tag, and an
explicit version higher than it is the way out.

The version is resolved by the `release-version` action. svu is installed (`setup-svu`, pinned with
its checksum) only when no version is given, so a version typed by hand releases even while
GitHub's release downloads fail. Only strict `vMAJOR.MINOR.PATCH` tags are releases
(`RELEASE_TAG_REGEX` in the workflow and in `scripts/release-images.sh`,
`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`): an explicit `01.2.3`, `1.02.3`,
`1.2.3-rc.1`, `1.2.3+meta`, `1.2` or `v1.2.3.4` is refused. Every lookup filters the full tag list
through that regex, never through a glob, so pointer tags (`latest`, `v1`), pre-releases and
malformed tags can never become the current version, and `svu` is given the exact tag to count from,
literally.

### Stray local tags

CI fetches only the tags on `origin`. A local `svu next` reads every local tag, so before reasoning
about versions locally, drop the tags `origin` does not have:

```bash
git fetch --prune --prune-tags origin
```

## Why the build happens before the tag

Once the repository is public, its tags are protected by an "Immutable tags" ruleset (no update, no
deletion, no bypass), managed in [gh-leinardi-iac](https://github.com/leinardi/gh-leinardi-iac). A
"delete the tag on failure" cleanup step cannot work there: a failed release would leave a tag
nobody can remove. So everything that can fail happens before the tag exists, and everything after
it can be finished by a re-run on the tagged commit.

The run has five jobs:

1. **`guard`**: refuse anything but `main`, failing rather than skipping when `github.ref` is not
   `refs/heads/main`; then resolve the version, as in [Versioning](#versioning), and read the stamps
   from the commit: a fixed seven-character commit prefix, the commit date in UTC and the commit
   time.
2. **`ci-green`**, after `guard`: `require-ci-green` on the commit, twice. CI's run for the
   push of this exact commit to `main` (`.github/workflows/ci.yaml`, its `ci-result` job) must have
   concluded `success`, and so must the integration workflow's run for the same push
   (`.github/workflows/integration.yaml`), its `integration` job (the black-box suite's verdict).
   This replaces the release-time lint, tests and full image tests ([What CI
   proves](#what-ci-proves)).
3. **`audit`**, alongside the two: `make audit-deps` (`npm audit` of `web/` and
   cargo-deny over the Rust workspace), because advisories are published every day. It needs
   nothing and nothing needs it, so it runs while the `build` job builds: the release job waits for
   it (`require-job-success`) only right before its last look at the remote's tags, ahead of its
   first step that publishes anything, and stops unless it passed in the same run attempt.
4. **`build`**, after `guard` and `ci-green`: the web UI and the four release binaries, with
   `make rust-release-binaries`, the make target CI builds them with, the pinned Rust and the Node
   line (on a recovery, the releases the tag records, through `toolchain-recover`). A build runs
   the dependencies' build scripts, procedural macros and npm packages, so this job can only read
   the contents: no write permission, no OIDC token, no secret, no registry login and not the
   `release` environment. It hands the binaries to the release job as the workflow artifact
   `release-binaries-<version>-<attempt>`, and their sha256s and the toolchains it built with
   (`toolchain-record`) as job outputs. The toolchains are recorded here because the Node line
   resolves to the newest patch the runner has, which another job's runner may not share.
5. **`release`**, after `build`, in the `release` environment: the only job that can write, which
   compiles nothing (`meta/tests/release.rs` refuses a build step in it and in the script it runs).
   It checks the Dockerfile pins (`check-pinned-bases` over `deployments/docker/*.Dockerfile`, as
   CI does), starts the job-local registry, and then **decides the mode**
   (`scripts/release-images.sh mode`) from the Git tag on the remote and each image's `:<version>`
   on GHCR, and nothing else, since nothing else survives a runner. Only "not found" (the registry
   answering `manifest unknown` or `name unknown`) counts as absent: an authentication or network
   error stops the run.

   | Git tag | Every image `:<version>` | Mode |
   | --- | --- | --- |
   | absent | all absent | **Fresh** |
   | absent | any present | **Stop before tagging.** The version is held by an image |
   | on another commit |  | **Stop.** Tags are immutable: release a higher version |
   | on this commit | any present without this workflow's signature, or its attestation for this commit | **Stop: needs a human** |
   | on this commit | all present, signed and attested by this workflow for this commit | **Recovery, reuse** |
   | on this commit | the rest | **Recovery, publish** |

   In a recovery each image is decided on its own: one already signed and attested for this commit
   is reused by digest, one that is absent is published. A run can fail between two images, and the
   re-run finishes the others. A stop exits 4 with nothing pushed and no tag touched.

   A tag that `guard` did not see yet, such as one pushed by hand during the build, stops the run
   too: the `build` job did not use the toolchains it records. "Re-run all jobs" then sees it.

   A fresh release takes all four binaries from the `build` job, and a recovery only the ones that
   are not published ([Recovering a failed publish](#recovering-a-failed-publish)). A new tag is
   then created **locally only**, annotated with the exact toolchains the `build` job recorded (see
   [Reproducible binaries](#reproducible-binaries)).

A **fresh** release then runs these steps. They are numbered because the other modes are defined by
them, and each packaging step is a subcommand of `scripts/release-images.sh`, which records itself
in a ledger and refuses (exit 3, nothing pushed) to run before the step it needs, so a reordered
workflow cannot break the order:

1. **Take the binaries the `build` job built once** (`make rust-release-binaries` runs
   `make web-build` first, for the SPA the controller embeds). Each must have the sha256 that job
   recorded. `checksums.txt` is written over all four with `sha256sum`: the release job runs no
   make.
2. Give Buildx the host network, so it can push to the registry inside the job (`registry:3.1.2`,
   pinned by digest).
3. **Build each image once** (`build`): the Dockerfile's `prebuilt` target, for both platforms,
   with `dist/` as the `dist` build context, so the image binary is the release asset. Each index is
   pushed by digest to the local registry, with the SBOM and `mode=max` provenance, every layer
   recompressed as gzip: the `dhi.io` base layers are zstd, and for a zstd image skopeo rewrites the
   index entries with a compression annotation, which the digest-preserving copy in step 7 then
   refuses. There is no layer cache, and no other image build: what is tested and scanned is what
   is published. The `prebuilt` targets compile nothing.
4. **Smoke-test and scan every platform image** (`scan`), each pulled back from the local registry
   by its own digest: `scripts/image-test.sh --tier smoke` checks that the image is the platform's,
   that its binary's sha256 is the release asset's, that `--version` prints this release's version
   and that the labels carry its version, commit and date (arm64 under QEMU). A build that lost a
   build argument fails here, before the tag. Then Trivy scans each one (see
   [The scan gate](#the-scan-gate)).
5. **Require the audit**: the release job waits for `audit` to have passed in this run attempt,
   right before the next one, the first that publishes anything.
6. **Push the Git tag** (`git-tag`), the point of no return. First the highest released version is
   read again from the remote, because a tag can arrive from outside the workflow while it builds: a
   fresh release that is no longer the highest fails with nothing pushed. Then the tag and every
   image's `:<version>` are checked absent once more, with the same fail-closed lookup, and
   `git push origin <version>` runs. The checkout keeps no credentials; the token reaches this one
   command as an HTTP header.
7. **Copy to GHCR, untagged** (`copy`): `skopeo copy --all --preserve-digests` from the local
   registry to `ghcr.io/leinardi/runhold-<image>@<digest>`, with skopeo pinned by digest. Each index
   keeps its digest, and its SBOM and provenance manifests come along.
8. **Verify the copy** (`verify`): the index GHCR serves under the digest is hashed and must equal
   the scanned digest, hold the scanned platform images, and carry one SBOM and one provenance
   attestation per platform.
9. **Attest and sign** (`attest-build-provenance`, then `attest-sign`): each digest is attested,
   and the script requires that attestation before it signs the digest keyless and verifies the
   signature.
10. **Tag** each digest `:<version>` (`tag`), after checking once more that the tag is absent: a
    version tag that appeared since is never overwritten.

The binary attestations, the release assets and the latest pointers follow, in every mode, as
described under [Recovery guarantees](#recovery-guarantees).

### Reproducible binaries

Everything stamped into an artifact comes from the commit rather than from the clock: the version in
the binaries, the version, a fixed seven-character commit prefix and the commit date in the image
labels, and the commit time as BuildKit's `SOURCE_DATE_EPOCH`. The binaries are built by
make-common's [`.mk/rust-release.mk`](../../.mk/rust-release.mk): one `cargo zigbuild --release
--locked` run per platform builds both binaries, with `Cargo.lock`, the pinned zig (`0.17.0`) and
cargo-zigbuild (`0.24.0`, `make rust-zigbuild-check` refuses any other release), and `RUSTFLAGS` set
rather than inherited, to `--remap-path-prefix` the checkout, the cargo home and the toolchain's
`rust-src`. The remaps do not reach the C code: aws-lc-sys remaps its own sources
(`-ffile-prefix-map`), and SQLite's leave no path. So a binary carries no path of the machine that
built it, and a re-run of the same commit produces the same bytes, which is what lets a recovery
check published assets by sha256. A build with rust-common patched to a local path is the exception:
its bytes follow that path.

The toolchains are the one gap. Rust is exact (`rust-toolchain.toml` names `1.98.1`), but the SPA
is built with the newest patch of the Node 24 line on the day the job runs, so a recovery a week
later could embed different bytes. The tag message therefore records the exact versions, written by
[`toolchain-record`](https://github.com/leinardi/gh-composite-actions/tree/main/toolchain-record)
(`toolchains: rust,node`) in the `build` job, and a recovery switches to them there, before
building, with
[`toolchain-recover`](https://github.com/leinardi/gh-composite-actions/tree/main/toolchain-recover),
which downloads each recorded release, checks it against its published checksum and verifies that
it took. It fails closed: a tag without those lines, created outside this workflow, or a switch that
does not take fails the `build` job, which stops any run that still needs a binary from it.

The images are not byte-reproducible: their provenance records the build itself, so two builds of
the same commit have different index digests. That is why a recovery never compares a rebuilt index
with a published one, and never rebuilds a published one. The `dhi.io` bases are pinned by an
explicit tag, not by digest (see [What the workflows trust](#what-the-workflows-trust)), so a
recovery rebuild can use a newer rebuild of the same tag than the first attempt did, and it is
smoke-tested and scanned like any other build.

## What CI proves

The release runs no lint, no test suite and only the smoke tier of the image tests. That is sound
only because CI already ran them on the same inputs, and the `ci-green` job pins that to the commit
being released:

- **The same commit.** `require-ci-green` accepts only a `push` run of `ci.yaml` whose head is the
  release's own SHA, on `main`, and its `ci-result` job must have passed. It accepts the
  integration workflow's `integration` job only on the same terms.
- **The code was tested on that commit.** `ci-result` needs every other job of `ci.yaml`
  (`meta/tests/ci_gates.rs` fails otherwise): `pre-commit-all` (every hook on every file, but the
  ones a dedicated job runs), the `rust` job (rustfmt, clippy, the tests, the docs, cargo-deny's
  licences, bans and sources over the workspace, the bans of each shipped crate's graph, and the
  sqlx offline query cache), `repo-gates` (the meta-tests), `web`, `pinned-bases`,
  `compose-tool-pins`, `credentials` and `image`. The reviewdog jobs (`actionlint`,
  `pre-commit-hooks`, `markdownlint`, `shellcheck`, `yamllint`) and `conventional-commits` need a
  pull request, so a push skips them.
- **The advisories were not checked there.** A push skips `audit` too: an advisory is about the day
  and not about the commit, so the release runs its own `audit` job, and the
  [scheduled scan](#scheduled-scan) audits `main` every day.
- **The packaging was tested on that commit.** The `image` job runs on every push to `main`, and on
  every pull request except one that changes only documentation or the web UI
  ([Path filters](#path-filters)), once per platform. It builds the SPA and the static binaries with
  `make rust-release-dist`, which runs the release's own `rust-release-binaries`, then each
  image's `prebuilt` target from them (`make image-build-test`, through `scripts/image-test.sh`):
  - **linux/amd64, the full tier** (`IMAGE_TEST_TIER=full`): the smoke tier's checks; the binary is
    a static ELF of the platform's machine, `0755 root:root`; the image config (user, volumes,
    entrypoint, ports, health check, labels) is the one its Dockerfile writes; a refused command
    line exits 2 and a config problem exits 1. Then per image: the controller serves the SPA,
    runs as `65532`, becomes healthy hardened (read-only root, no-new-privileges, every capability
    dropped) on a fresh volume that outlives the container, honours `RUNHOLD_DB__PATH` and exits 0
    on SIGTERM; its binary and the agent asset pass testenv's identity check, the running
    controller reports the stamped version, a job scheduled in `Europe/Berlin` next fires at that
    zone's instant in UTC, and a public `ghcr.io` tag looks up through the image's own root store
    to the digest the host resolves; each agent, beside the prebuilt controller, enrolls and
    is listed degraded without the Docker socket and online with it; agent-compose's Docker CLI and
    Compose plugin are byte for byte those of the images its Dockerfile pins.
  - **linux/arm64, the reduced tier** under QEMU (`IMAGE_TEST_TIER=reduced`): the same up to the
    image config.

  Both check that each image binary is byte for byte the `dist/` asset built in the job. The
  binaries against a real Docker Engine are `integration.yaml`'s job, not this one: its `suite` jobs
  run `make rust-test-integration`, the black-box suite, in two shards, on every push to `main` and
  on the same pull requests as `image`. They build them in the `dist-local` profile, the release
  profile without fat LTO and the single codegen unit; only `image` runs the release profile's own
  binaries. `ci-result` cannot need a job of another workflow, so `ci-green` reads that push run's
  job separately ([Required checks](#required-checks)).
- **The same build.** CI and the release build the binaries with the same make target, the same
  `rust-toolchain.toml`, and zig and cargo-zigbuild at the versions `.mk/rust-release.mk` pins (both
  workflows pass `setup-zigbuild` the same versions and archive sha256s), and the images from the
  same Dockerfile targets and build context shape. The stamps differ: CI stamps the version
  `v0.0.0-ci`.
- **The same base tag, not always the same base digest.** The `dhi.io` bases are pinned by tag,
  deliberately not by digest: dhi.io rebuilds its tags too often for digest pins to be worth
  following by hand. `check-pinned-bases` (with `tag-only-images: dhi.io`) fails CI and the release
  on a `dhi.io` base with no explicit tag or on `latest`, on any other image without a digest, and
  on any download not followed by a checksum check. So the release may build on a newer dhi.io
  rebuild of `dhi.io/static:<tag>` than the one CI tested. That is the accepted trade-off of
  pinning by tag: what covers the base the release ships is the release's own smoke test and scan
  of that exact image, both before the tag.

A pull request **from a fork** gets no `DHI_TOKEN`, and the bases cannot be pulled without a login.
There the `credentials` job says so in a notice, the `image` job is skipped, and `ci-result` fails
with the reason rather than passing on a gate that tested nothing (see
[Fork pull requests](#fork-pull-requests)). Any other run without the secret fails `credentials`.

What only the release can see is what changed since: a vulnerability published after CI ran (the
scan and the audit run at release time for that reason), a newer rebuild of a base tag, and a
broken image build, which the smoke tier on the release's own build catches before the tag.

## The scan gate

The gate fails on a `HIGH` or `CRITICAL` vulnerability **with a fix upstream**; the findings with no
fix yet are left out (`--ignore-unfixed`), since nothing in this repository can fix them. The
release's scan is `scripts/release-images.sh scan`: `trivy image --scanners vuln --severity
HIGH,CRITICAL --ignore-unfixed --ignorefile .trivyignore.yaml` on each platform digest, with any
`TRIVY_*` setting of the environment unset. Trivy is always its latest release, never pinned
(`aquasecurity/setup-trivy` with `version: latest`), so every scan runs the newest checks; its
vulnerability database is fetched at run time, which is the point of scanning at release time. The
release job requires Trivy: only the [rehearsal](#the-rehearsal) records a missing Trivy as
unverified.

The bases' findings count the same as the images' own: a fixable finding in `dhi.io/static` fails
the release too. Its fix is usually dhi.io's next rebuild of the tag, which the next release picks
up by itself, or a newer tag, which Dependabot proposes. agent-compose also ships two binaries
built upstream, the Docker CLI and the Compose plugin, copied from images its Dockerfile pins by
digest; their fix is a bump of that pin. Until a fix ships, a reviewed entry in
[`.trivyignore.yaml`](../../.trivyignore.yaml) is the only way past the gate, scoped to the paths or
purls it was found in, with a statement saying why and an expiry date Trivy enforces. When an entry
expires, bump what carries the fix if it is out, otherwise extend the date with a fresh reason.

The [scheduled scan](#scheduled-scan) does the routine part. On Mondays, once an entry expires within
ten days, its `ignorefile` job (gh-composite-actions' `trivyignore-refresh`) scans both platform images
of every `:latest`, of the Dockerfiles' bases and of the two pinned upstream images with the latest
Trivy, without the ignore file. It then opens a pull request that drops the entries no image needs
any more and extends the rest by 30 days; it never adds one. Review it (a statement may name an
outdated version) and merge it. The pull request also lists the findings no entry covers, and the
upstream images have some in files Runhold does not ship. It is opened with a GitHub App token
([One-time setup](#one-time-setup)), since one opened with `GITHUB_TOKEN` starts no `pull_request`
workflow and `ci-result` would never report on it.

The Rust binaries are not built with `cargo auditable`, so Trivy cannot see their crates;
cargo-deny, in the `audit` job and CI, is the check for them.

## Dry runs

`dry_run: true` rehearses a fresh release on GitHub. The `guard`, `ci-green`, `audit` and `build`
jobs run as in a real run. The release job first decides the mode a real run would take, read-only
against GHCR and `origin`, so it stops where a real run would stop (the version held, or a human
needed). It then runs every packaging step of a fresh release against a **second job-local
registry** in place of GHCR: the binaries for both platforms, the build, the smoke tests and the
scans, a marker directory in place of the Git tag, the copy and its verification, a signature with a
throwaway key that never leaves the runner and never reaches a transparency log, and the version
tags. The image attestations are recorded unverified. It also runs the binary attestation check, as
a rehearsal, but attests nothing. It creates no tag, pushes nothing to GHCR or `origin`, and drafts
no release.

The job summary shows the version, the previous tag, whether the version was explicit, the mode a
real run would take, the toolchains, the ledger of the packaging steps and the checksums. The
binaries are uploaded as the workflow artifact `binaries-<version>-<attempt>`. A dry run with no
version is also the quickest way to see what version the commits would produce.

## The rehearsal

`make release-rehearsal` runs the same `scripts/release-images.sh` steps, without GitHub, between
local registries (`registry:3.1.2`, pinned by digest): a source registry, which a fresh runner
loses, and destinations standing in for GHCR. A marker directory stands in for the Git remote's
tags, and a throwaway cosign key, deleted on exit, signs without a transparency log. It builds the
release assets first, with the stamps `REHEARSAL_VERSION` (default `v0.0.0`), `REHEARSAL_COMMIT` and
`REHEARSAL_DATE` (default the commit's), and needs Docker with Buildx, the `dhi.io` login, QEMU for
arm64, cosign, and Trivy for the scan gate. It uses four local ports from `REHEARSAL_PORT` (default
`5170`). The scenarios, in [`scripts/release-rehearsal.sh`](../../scripts/release-rehearsal.sh):

1. **Fresh-runner recovery.** A fresh run publishes the controller fully (copied, signed and
   version-tagged) and stops before the agents. A fresh runner (a new source registry, a new Buildx
   builder without cache, a new ledger) decides **Recovery, publish**, reuses the controller by
   digest after verifying its signature, without building, copying, signing or tagging it again,
   and publishes both agents. A third run decides **Recovery, reuse**. The
   reused images are held to `dist/`, and another build's binary stops the run.
2. **An interrupted copy.** A run stops after an untagged copy, before signing. The recovery
   rebuilds that image and publishes the new digest; the orphan stays untouched, untagged and
   unsigned.
3. **The stop rows.** A `:<version>` without the Git tag, a tag on another commit, and a
   `:<version>` without a valid signature (none, or another key's) each stop with nothing pushed and
   no tag touched.
4. **The order.** Every step run before the one it needs is refused, with nothing pushed.

Each step is logged passed, or **unverified** when a rehearsal cannot prove it; nothing unverified
is ever logged passed. Unverified, until the first real dispatch: GitHub's
`attest-build-provenance` and `gh attestation verify` (they need the Actions OIDC token), keyless
signing and verification under the release's identity, the push of the Git tag to `origin` and the
remote tag lookups, GHCR's answers (absent tags and repositories, authentication), the `build` job's
hand-over of its binaries and toolchain record (`meta/tests/release.rs` runs the steps that choose
and assemble them), the toolchain recover, and the release job's binary attestations, release assets
and pointers. The scan gate
is unverified too when Trivy is not installed, and when it is, it runs the installed release, not
necessarily the latest.

`make image-build-test` alone is no release proof: it loads one platform into the local daemon, and
proves nothing about the multi-platform indexes, the copy or the signatures.

## Recovering a failed publish

A recovery runs on the tagged commit, because that is the only commit the tag check accepts for an
existing tag. Two ways get there:

- **"Re-run all jobs" on the failed run.** This is the default, and it always works: a re-run keeps
  the original run's commit and inputs, whatever has been merged since, and that commit's CI already
  passed. A run that derived its version works too: the tag already on `HEAD` makes the version step
  treat it as a recovery rather than as "nothing to bump". Use "Re-run all jobs", not "Re-run failed
  jobs", unless `audit` itself failed: the release job accepts only an `audit` of its own attempt
  (`require-job-success` never trusts an earlier attempt's pass), and "Re-run failed jobs" does not
  re-run an `audit` that passed, so the release would wait for it until the step times out. After a
  failed `audit`, "Re-run failed jobs" keeps the `build` job that passed, and the release job takes
  the artifact of the attempt that built it.
- **A fresh dispatch with the same version, given explicitly.** A dispatch always runs on the
  current `main` head, so this works only while `main` still points at the tagged commit.

Either way the mode decision sees the tag on `HEAD` and picks one of two recoveries:

- **Recovery, reuse**, when every image's `:<version>` exists and carries this workflow's keyless
  signature and its attestation for this commit, both checked by digest. No image is built,
  copied, signed or tagged again, and only the binaries with no release asset come from the `build`
  job. The reused platform images are scanned, and a finding shows as a failed step that does
  not fail the run: the images are already published and immutable.
- **Recovery, publish**, when the tag exists and at least one image's `:<version>` does not. The
  absent images are built from the published binaries and, for those with no release asset, the
  `build` job's, then smoke-tested, scanned, copied, verified, attested, signed and tagged; the
  present ones are verified as above and reused by digest, never rebuilt. The Git tag step only
  checks that the tag is still on this commit. If a scan now fails, because a fixable vulnerability
  was published since, **the version is abandoned**: its tag stays, with some images missing, and
  the fix goes out as a higher version.

Each binary is decided on its own, the same way in both. **A published one wins over a rebuilt
one:** it is downloaded from the GitHub release and must pass `gh attestation verify` for this
workflow and this commit, or the run stops. The `build` job runs before that decision, so it builds
all four in every run, with the recorded toolchains, and the release job takes only the ones that
are published nowhere. A recovery that takes none therefore finishes even when the `build` job
failed, timed out or was skipped. One that needs a built binary stops instead, before anything more
is published, and never falls back to an earlier attempt's artifact.

A reused image is then held to the binaries (`scripts/release-images.sh match`): on each platform
its binary must be the one in `dist/`, byte for byte, or the run stops for a human before anything
is attested or published. So a rebuilt asset that came out different never ships beside an image
that runs other bytes.

A run stopped after an untagged copy, before signing, leaves an **orphan digest** on GHCR. No
verified digest survives without its version tag, so the recovery rebuilds that image (its index
digest may differ, since the images are not byte-reproducible) and publishes the new digest; the
orphan is left untouched and never tagged.

The workflow artifacts carry the run attempt in their names (`release-binaries-<version>-<attempt>`,
`binaries-<version>-<attempt>`), because a re-run stays inside the same workflow run and
`upload-artifact` refuses to overwrite the first attempt's upload. There is no cleanup step and the
tag is never deleted. If the release is wrong rather than incomplete (the wrong commit, a bad
build), the answer is a new version, not a moved tag.

The stop rows of the mode table are for a human. **The version is held by an image with no tag:**
something published `:<version>` without this workflow tagging the commit; nothing was pushed, and
the answer is to release a higher version. **The tag is on another commit:** tags are immutable,
so release a higher version. **The tag is on this commit but an image is not signed or attested by
this workflow:** a tag this workflow did not produce is holding the version; nothing more is
published and the image tag is never overwritten. **A published image runs another binary than the
one about to be published:** the rebuild was not reproducible; find out why, and release a higher
version.

## Recovery guarantees

One rule governs every publishing step: **a published artifact is never replaced, and it is reused
only once it is proven to be this run's**, never because something with the right name exists.

- **The images.** A new image is copied to GHCR by digest with no tag, verified, attested and
  signed, and only then tagged `:<version>`, so a version tag only ever points at a digest this
  workflow tested, scanned, attested and signed. An untagged digest left by a failed run is inert.
  A reused image must carry this workflow's cosign signature (identity
  `https://github.com/leinardi/runhold/.github/workflows/release.yaml@refs/heads/main`, issuer
  `https://token.actions.githubusercontent.com`) and pass `gh attestation verify
  oci://<image>@<digest> --repo leinardi/runhold --signer-workflow
  leinardi/runhold/.github/workflows/release.yaml --source-ref refs/heads/main --source-digest
  <commit>`, both checked by the mode decision first; one without them stops the run for a human.
- **The release assets.** The release is created as a draft if it does not exist. Each expected
  asset (the four binaries and `checksums.txt`) is inventoried one by one: a present asset is
  downloaded and compared by sha256 with this run's, and with the published `checksums.txt` when
  that is present, and a mismatch fails the run; a missing asset is uploaded, never with
  `--clobber`. An asset that is not expected fails the run.
- **The binary attestations.** The binaries are the same bytes on every run, so an attestation an
  earlier run made for one is reused, not duplicated:
  [`binary-attestation-status`](https://github.com/leinardi/gh-composite-actions/tree/main/binary-attestation-status)
  looks up each binary's sha256, attests only the ones with no attestation, and fails closed on an
  answer it cannot classify or an attestation this workflow did not produce.
- **The latest pointers.** `:latest` and `:<major>` on the three images, and the GitHub "Latest"
  marker, move only if the version is still the highest when that pointer is moved: the highest
  remote tag is read again immediately before retagging the images, and again immediately before
  the release is published out of draft.

The last one is **best-effort, not atomic**. GHCR tags and GitHub releases cannot be updated
together, so a tag created outside this workflow in the seconds between the two moves can still
leave them disagreeing. The run then warns rather than moving anything back. Re-dispatch the higher
version, whose own late checks repoint them, or, if that tag has no images, retag by hand after
verifying the digest:

```bash
IMAGE=ghcr.io/leinardi/runhold-controller   # and runhold-agent, runhold-agent-compose
DIGEST=sha256:...   # the digest of the image that should be latest
gh attestation verify "oci://$IMAGE@$DIGEST" --repo leinardi/runhold \
  --signer-workflow leinardi/runhold/.github/workflows/release.yaml --source-ref refs/heads/main
docker buildx imagetools create -t "$IMAGE:latest" -t "$IMAGE:<major>" "$IMAGE@$DIGEST"
```

## Scheduled scan

A release is scanned once, when it is built, but vulnerabilities keep being published.
[`.github/workflows/scheduled-scan.yaml`](../../.github/workflows/scheduled-scan.yaml) resolves each
image's `:latest` to its index digest once, scans the `linux/amd64` and `linux/arm64` images by
their own digests with `trivy-gate` (the latest Trivy, the release's settings and ignore file), and
runs `make audit-deps` over `main`'s dependencies. Any finding the release would fail on fails the
run. The published images are immutable, so the fix is a new release, or a reviewed entry in the
ignore file. It runs every day (06:17 UTC) and on dispatch: the `audit` job of `ci.yaml` runs only
on a pull request that changes the dependencies, so this is what finds an advisory published against
the others. The workflow stays disabled until the first release, since before then there is no
`:latest` to scan ([going
public](going-public.md#9-re-enable-the-workflows-disabled-while-private)).

## Dependabot

[`.github/dependabot.yml`](../../.github/dependabot.yml) checks every ecosystem monthly, with a
seven-day cooldown, one grouped pull request per entry (the web UI has two). The commit prefix
decides whether a merge releases anything ([Versioning](#versioning)):

| Entry | Directory | Prefix | Ignored |
| --- | --- | --- | --- |
| `github-actions` | `/` | `chore(deps)` |  |
| `pre-commit` | `/` | `chore(deps)` |  |
| `docker` | `/deployments/docker` | `fix(deps)` | `node` `>= 25`; `rust` |
| `cargo` | `/` | `fix(deps)` |  |
| `npm` | `/web` | `fix(deps)`, `chore(deps)` for devDependencies | `typescript` `>= 6`; `@types/node` `>= 25` |

- **The docker entries** move the bases and the pinned images the Dockerfiles copy from (the Docker
  CLI and the Compose plugin in agent-compose), which ship in the images, so they are `fix(deps)`.
  Both read the `dhi.io` registry through the Dependabot secret `DHI_TOKEN`
  ([One-time setup](#one-time-setup)). The Node cap keeps the controller's web stage on the LTS
  line every `setup-node` step names; raise it by hand with them.
- **The Rust builder, `dhi.io/rust`, is ignored**, because its tag moves together with
  `rust-toolchain.toml`, the Dockerfiles' `RUST_VERSION` and the musl `rust-std` sha256s, which
  Dependabot cannot move together (see [Bumping the Rust toolchain](#bumping-the-rust-toolchain)).
- **The cargo entry is `fix(deps)` for every crate**, test and tooling crates included: one
  `Cargo.lock` holds the product crates and the rest, so a lockfile bump can change the binaries.
- **No Dependabot release is automatic.** `release.yaml` runs on `workflow_dispatch` only, so a
  merged `fix(deps)` is released by the next dispatch, with the rest of `main`.

## What the workflows trust

**Every action is pinned to a full commit SHA**, with the version in a trailing comment, in every
workflow (`meta/tests/workflows.rs` fails on one that is not). A tag is a mutable pointer, and an
action that moves, or whose repository is compromised, would execute inside the release job, which
holds `contents: write`, `packages: write` and an OIDC identity. For the same reason that job runs
nothing from the dependency graph: the `build` job compiles, with a token that can only read.
Dependabot's `github-actions` ecosystem updates the pins. The one exception is the maintainer's own
pull request reviewer in `ai-review.yaml`, called at `leinardi/ai-code-review@v1` so that its
releases reach every repository; that workflow runs on `pull_request_target`, and runs no code of
the pull request.

**Every image the release job runs is pinned by digest**: the job-local registry
(`REGISTRY_IMAGE` in the workflow's `env`), skopeo (`SKOPEO_IMAGE` in `scripts/release-images.sh`),
the QEMU emulator image and the Dockerfile frontend (`# syntax=…@sha256:…`). Dependabot updates
none of them, so they are bumped by hand, resolving a new digest with
`docker buildx imagetools inspect <image>:<tag>`. **The `dhi.io` bases are pinned by tag,
deliberately not by digest**, because dhi.io republishes its tags often to ship security fixes:
`dhi.io/static` for every shipped image, `dhi.io/node` for the controller's web stage and
`dhi.io/rust` for the build stages and the controller's `data` stage, each with an explicit tag
other than `latest` (`check-pinned-bases`, `meta/tests/dockerfiles.rs`). The
other images in the Dockerfiles are pinned by tag and digest. Trivy is deliberately not pinned:
the scans run its latest release, so they always apply the newest checks. svu
and cargo-deny are pinned with their checksums inside the gh-composite-actions that install them;
zig's and cargo-zigbuild's are written out in the workflows, so a bump of the action cannot move
them.

**The binaries are built outside Docker, once.** The `build` job's `rust-release-binaries` gets zig
and cargo-zigbuild from gh-composite-actions' `setup-zigbuild`, at the versions and sha256s
`.mk/rust-release.mk` pins, and Rust from `rust-toolchain.toml` (`rustup toolchain install`), or, on
a recovery, the release the tag records. The images' `prebuilt` targets never run the web or build
stages: they COPY the binaries. The controller's `prebuilt` target still pulls `dhi.io/rust` for its
`data` stage, which only makes the empty state directory, so the release job needs the `dhi.io`
login for it and for `dhi.io/static`.

**Workflow tokens are read-only by default.** Each workflow sets `permissions: contents: read` at
the top, and only the jobs that need more say so: the reviewdog jobs in `ci.yaml` add
`pull-requests: write` to post their review, the warm-ups' calling jobs add `actions: write` so the
reusable workflows can prune older caches, `ci-green` adds `actions: read`, and the release job, the
only one of `release.yaml` that can write, adds `contents: write`, `packages: write`,
`id-token: write`, `attestations: write` and `actions: read` (to read the `audit` job), in the
`release` environment. `ai-review.yaml`'s `review` job adds `pull-requests: read`, and its `resolve`
job `contents: write` and `pull-requests: write`.

**Caches.** The release's Rust build cache is its own (`prefix-key: release`), restored and saved
only by the `build` job, which runs on `main` only, and so is its npm cache (no other job uses
`setup-node`'s cache). The release job restores no Actions cache at all, since any job on `main`,
the `build` job with its third-party code included, can write one: `setup-qemu-action` and
`setup-buildx-action` would by default, so it sets `cache-image: false` and `cache-binary: false`.
CI's Rust caches (the `shared-key`s `ci` for the `rust` job, `ci-static-<arch>` for `image` and
`ci-integration-dist-local` for `integration.yaml`) are saved only on `main`, so no pull request can
seed a cache the release reads; the web and pre-commit caches pull requests restore are written only
by the warm-ups, on `main`. A cache only speeds the build: the binaries come from `Cargo.lock` and
the remapped, pinned toolchain either way, and a recovery checks them by sha256 against what was
published. No image build uses a layer cache.

## One-time setup

Do these once the repository is public, **before the first dispatch**, dry runs included.

### Environment and credentials

1. **Create the `release` environment** and restrict it to `main` with a deployment branch rule, as
   a server-side second line of defence behind the `guard` job. A run that references a missing
   environment creates it with no protection rules. Add required reviewers too if a release should
   wait for a human. Leave the "Immutable tags" ruleset exactly as it is; the release job is
   written for it.
2. **The `dhi.io` token.** The bases cannot be pulled without a login (the user name is
   `leinardi`, written in the workflows and in `.github/dependabot.yml`), so two secrets hold
   `DHI_TOKEN`:
   - a **repository** Actions secret (`gh secret set DHI_TOKEN`), read by CI's `credentials` and
     `image` jobs, which run on pull requests and pushes outside any environment, by the scheduled
     scan's `ignorefile` job and by the **release** job. There is deliberately no copy on the
     `release` environment: it would hold the same pull-only token that CI already exposes to every
     workflow run on a branch of this repository, so it would protect nothing and only add a second
     place to rotate. Revisit this only if the release ever gets a token of its own. An environment
     secret of that name would shadow the repository one for the release job, so rotating the
     repository secret would miss it: if one exists, delete it (`gh secret delete DHI_TOKEN --env
     release`);
   - **Dependabot**, which does not see Actions secrets: both to update the `dhi.io` tags (the
     `dhi` registry in [`.github/dependabot.yml`](../../.github/dependabot.yml)) and for CI's `image`
     job on its pull requests (`gh secret set DHI_TOKEN -a dependabot`). This one is needed while
     the repository is still private too, for the Dependabot entries the file holds.

   The `DHI_USERNAME` variable is no longer read; remove it.

   The GitHub App that opens the pull requests of the scheduled scan's `ignorefile` job is installed
   on this repository, with contents and pull requests write, and named by the repository variable
   `TRIVYIGNORE_APP_CLIENT_ID` and the repository secret `TRIVYIGNORE_APP_PRIVATE_KEY`.
3. **Manage the repository in gh-leinardi-iac**: the "Immutable tags" ruleset, the default-branch
   ruleset and its required checks ([Required checks](#required-checks)), and private
   vulnerability reporting.
4. **Enable the scheduled scan** after the first release (see [Scheduled scan](#scheduled-scan)).

### Required checks

A failing CI job does not block a merge on its own: the `main` ruleset needs a required status
check for that. The rulesets are managed as code in
[`leinardi/gh-leinardi-iac`](https://github.com/leinardi/gh-leinardi-iac), never by hand or with
`gh api`: a change to them is a pull request there.

The checks of CI to require are `ci-result` and `integration`, set there as
`default_branch_required_checks = ["ci-result", "integration"]`. `ci-result` needs every other job
of `ci.yaml` and fails unless each one succeeded, or was skipped because the run does not need it
(gh-composite-actions'
[`ci-result`](https://github.com/leinardi/gh-composite-actions/tree/main/ci-result)): the
pull-request-only jobs off pull requests, and the jobs the [path filters](#path-filters) name. A new
`ci.yaml` job therefore becomes required by joining `ci-result`'s `needs` and the `jobs` it passes
the action, not the ruleset, and GitHub counting a skipped required job as passing is why the jobs
themselves are not listed. `integration` runs in `integration.yaml`, which `ci-result` cannot need,
so it is required by name, and gives its verdict with the same action. Neither workflow filters its
triggers by path, so every required check of CI reports on every pull request. The reviewer's check,
`ai-code-review (main)`, is required too ([AGENTS.md](../../AGENTS.md#pull-request-reviews)).

### Path filters

A pull request skips the jobs its changes cannot affect.
gh-composite-actions'
[`ci-changes`](https://github.com/leinardi/gh-composite-actions/tree/main/ci-changes) decides from
the rules in [`.github/ci-changes.rules`](../../.github/ci-changes.rules), for the `changes` jobs of
`ci.yaml` and `integration.yaml`:

| A pull request that changes only | Skips |
| --- | --- |
| documentation (`docs/`, any `.md` file) or the web UI (`web/`) | `image`, `compose-tool-pins` and `integration.yaml`'s `suite` |
| documentation, but nothing in `docs/design_system/`, the crates or `web/` | `rust` and `web` too |
| anything but the dependencies and what audits them | `audit` |

It reads the merge commit the run checked out and the rules of its first parent, the base, so a
rerun judges the revision it tests, and a pull request cannot loosen the rules that judge it.
Anything it cannot judge runs everything: a path no rule matches, a changed rules file, a commit
that was not fetched, an empty diff. A job is skipped only on an explicit `false`, so a failed
`changes` job skips none (`meta/tests/ci_gates.rs` checks the rules and the wiring). The filter is
inside the workflows, never on their triggers, so `ci-result` and `integration` still report:
`ci-result` and `integration` accept exactly the skips their `changes` job asked for. A push to
`main` runs every job but `audit` and the pull-request-only ones, since the release gates on that
push's runs and audits the dependencies itself.

The release does not depend on the rule: it reads `ci-result` of the commit's `ci.yaml` push run
and the `integration` job of its `integration.yaml` push run itself (`require-ci-green`, once for
each).

Once the ruleset is applied, open one pull request and confirm the required checks report under
exactly those names. A required check that never reports blocks every merge.

### Fork pull requests

A pull request from a fork gets no `DHI_TOKEN`, so its `image` job is skipped and `ci-result` fails
on purpose: nothing proved its packaging. To merge one, a maintainer pushes its commits to a branch
of this repository and opens a **replacement pull request** from it, where the `image` job runs in
full; the fork's pull request is closed in its favour. A fork's light pull request
([Path filters](#path-filters)) needs no image job, so it passes and merges as it is. Only merge
commits are enabled, so the contributor's commits land on `main` as they are.

### Bumping the Rust toolchain

One exact Rust release builds everything: `rust-toolchain.toml` (which the workflows install with
`rustup toolchain install`, so they name no release of their own) and the
`dhi.io/rust:<version>-debian13-dev` tag of the Rust Dockerfiles' stages. Dependabot ignores the
`rust` image on purpose: `dhi.io/rust` has no rustup, so each build stage adds the musl target by
unpacking `rust-std-<version>-<triple>.tar.xz` from static.rust-lang.org and checking it against a
sha256 written in the Dockerfile, and those archives must be the image's exact release. A bump is
therefore one hand-made commit that moves, together:

1. the image tag and `ARG RUST_VERSION` in every stage on it, in all three
   `deployments/docker/*.Dockerfile` (`meta/tests/dockerfiles.rs` fails when
   they differ from `rust-toolchain.toml`);
2. the `rust-std` sha256s in those Dockerfiles (the `.sha256` file published next to each archive);
3. `rust-toolchain.toml` and the root `Cargo.toml`'s `rust-version` (`meta/tests/toolchain.rs`
   holds them to one value).

zig and cargo-zigbuild are written in `.mk/rust-release.mk`, the Dockerfiles' build stages
(`ZIG_VERSION`, `CARGO_ZIGBUILD_VERSION` and their sha256s) and the `setup-zigbuild` steps of
`ci.yaml` and `release.yaml` (`zig-version`, `cargo-zigbuild-version` and the sha256 of each
`x86_64` archive, `zig-sha256` and `cargo-zigbuild-sha256`); move them together
(`meta/tests/toolchain.rs`).
`.mk/rust-release.mk` comes from make-common: set a new pin in the Makefile before its include, or
take it from a make-common release, never by editing the file. A release built after such a bump
produces new binary digests, as any toolchain change does; a recovery of an older release runs on
its own commit, which still names its own toolchain.

## Commit messages are checked on every pull request

Every commit must be a Conventional Commit with a scope (see
[CONTRIBUTING.md](../../CONTRIBUTING.md#commit-messages)). The local `commit-msg` hook only runs where
somebody ran `make pre-commit-install`, so the `conventional-commits` job in
[`.github/workflows/ci.yaml`](../../.github/workflows/ci.yaml) checks every commit of a pull request
again, `--force-scope` included. Merge commits are skipped. Only merge commits are enabled on this
repository, so every commit of a pull request lands on `main` as it is, and the pull-request title
never becomes a commit subject.
