# Contributing

## Prerequisites

- A Rust toolchain through [rustup](https://rustup.rs/): `rust-toolchain.toml` pins the release,
  its components and the musl targets, and rustup installs them on the first `cargo` call.
  pre-commit also builds the Dockerfile linter,
  [droast](https://github.com/immanuwell/dockerfile-roast), from source at its pinned rev
- A C compiler (`cc`), which the bundled SQLite and aws-lc, under rustls, build with
- Node.js 24 (for the `web/` frontend)
- `rsync`, for the Rust checks too: `make web-build` syncs the built SPA with it, and the meta-tests
  (`make rust-test`, `make rust-meta-tests`, `make verify-rust` and the hooks) run that sync
- Docker (for running integration tests, and for building container images, which only
  maintainers can do: see [Container images](#container-images))
- [`pre-commit`](https://pre-commit.com/) — install hooks once with `make pre-commit-install`
- [ShellCheck](https://www.shellcheck.net/) on PATH, at the release the shellcheck-py hook in
  `.pre-commit-config.yaml` wraps (CI installs it with `setup-shellcheck` from
  leinardi/gh-composite-actions): droast's required ShellCheck bridge runs it

## Building

```bash
make rust-build      # builds the Rust workspace, every target (unstamped, as the tests build it)
make build           # production build: the SPA, then dist/controller (SPA embedded) and dist/agent
make docker-build    # builds the container images
```

## Running locally

```bash
make web-install        # once: npm ci in web/ (the other web targets also install when the lockfile changes)
make run                # controller + agent dev stack on http://localhost:8080 (dist-local profile)
make web-dev            # Vite dev server only (http://localhost:5173)
make web-demo           # Vite dev server with fixture data (VITE_DEMO=1)
```

`make docker-run` starts the same stack from the container images instead, on
<http://127.0.0.1:8080> only; Ctrl+C removes what it created, and `make docker-run-clean` removes
what a killed run left behind. It builds the images, so it needs the login described in
[Container images](#container-images).

## Testing

```bash
make rust-test                        # the Rust tests
make rust-meta-tests                  # the repository's meta-tests (the meta crate)
make web-test                         # web unit tests (Vitest)
make web-lint                         # ESLint, then vue-tsc
make verify                           # everything: verify-rust, rust-test-testenv and verify-web
```

## Linting

```bash
make check           # runs the full pre-commit suite (cargo fmt, clippy, droast, shellcheck, etc.)
make check-stage     # same, but only on staged files
```

CI runs the same hooks over every file on every pull request and every push to `main` (the
`pre-commit-all` job in `.github/workflows/ci.yaml`). A pull request skips the jobs its changes
cannot affect: one that changes only documentation runs neither the Rust nor the web checks.
`ci-result` stands for every job, and it and `integration` are the required checks of CI.

## Container images

The images build on [Docker Hardened Images](https://www.docker.com/products/hardened-images/),
pulled from `dhi.io`, a registry that needs a login. **Building the images is maintainer-only**:
`make docker-build`, `make image-build-test`, `make image-source-check` and
`make image-test-controls` fail without that login, by design, not because of your setup. A pull
request from a fork gets no credentials either, so CI cannot build its images: one that changes the
images' inputs (Rust code, Dockerfiles, the workflows) is merged by a maintainer through a
replacement pull request ([docs/internal/release.md](docs/internal/release.md#fork-pull-requests)).
A pull request that changes only documentation or the web UI needs no image build and merges as it
is. The Rust and web checks and the integration suite run without the login.

## Branch and PR conventions

- Branch names: `feat/<short-description>`, `fix/<short-description>`, `chore/<short-description>`.
- Keep PRs focused; one logical change per PR.
- PR titles are short and in the imperative mood: _Add digest refresh endpoint_, _Fix service
  restart error handling_. The release notes list pull requests by title.
- All CI checks must pass before merge.

An automatic reviewer comments on pull requests. On one from a fork, a maintainer starts it. If one
of its findings is wrong, say why in its conversation.

## Commit messages

All commits must follow [Conventional Commits 1.0.0](https://www.conventionalcommits.org/en/v1.0.0/)
with a scope: `<type>(<scope>)[!]: <description>`. Use the package, area or component as the scope.
The `conventional-pre-commit` hook enforces this on `commit-msg` (installed by
`make pre-commit-install`), and the `conventional-commits` CI job checks it again on every pull
request.

```text
fix(terminal): close the session when the agent disconnects
feat(maintenance): add a prune retention window
docs(readme): document the agent-compose image
```

## Versioning

A release with no explicit version is derived by `svu` from the commits since the last `vX.Y.Z` tag,
so the commit type decides the version. Pick it by whether the change should ship: see
[AGENTS.md](AGENTS.md#commit-messages) for the table, and
[`docs/internal/release.md`](docs/internal/release.md) for how a release is cut.

Pull requests are merged with merge commits; squash and rebase merging are disabled. Every commit
therefore lands on `main` as it is, so each one needs a correct type and scope, not just the pull
request as a whole.

## Verification

After any change to the Docker integration path, verify against a live Docker daemon:

```bash
make rust-test-integration   # RUN=Test filters
```

The integration suite (`testenv/tests/integration`) runs the shipped binaries against Docker in
Docker, so it requires a running Docker daemon. After a Dockerfile change, also run
`make image-build-test`.
