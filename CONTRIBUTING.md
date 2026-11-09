# Contributing

## Prerequisites

- Go 1.26+
- Node.js (for the `web/` frontend)
- Docker (for building container images and running integration tests)
- [`pre-commit`](https://pre-commit.com/) — install hooks once with `make pre-commit-install`
- A Rust toolchain (`cargo`): pre-commit builds the Dockerfile linter,
  [droast](https://github.com/immanuwell/dockerfile-roast), from source at its pinned rev
- [ShellCheck](https://www.shellcheck.net/) on PATH, at the release the shellcheck-py hook in
  `.pre-commit-config.yaml` wraps (CI installs it with `setup-shellcheck` from
  leinardi/gh-composite-actions): droast's required ShellCheck bridge runs it

## Building

```bash
make go-build        # builds controller and agent binaries into ./dist/
make build           # production build: frontend + controller (SPA embedded)
make docker-build    # builds multi-arch container images for both binaries
```

## Running locally

```bash
make web-install        # once: npm ci in web/ (the other web targets also install when the lockfile changes)
make run                # controller + agent dev stack on http://localhost:8080
make web-dev            # Vite dev server only (http://localhost:5173)
make web-demo           # Vite dev server with fixture data (VITE_DEMO=1)
```

## Testing

```bash
make go-test                          # go test -race ./...
make web-test                         # web unit tests (Vitest)
make web-lint                         # ESLint, then vue-tsc
```

## Linting

```bash
make check           # runs the full pre-commit suite (golangci-lint, droast, shellcheck, etc.)
make check-stage     # same, but only on staged files
```

CI runs the same hooks over every file on every pull request and every push to `main` (the
`pre-commit-all` job in `.github/workflows/ci.yaml`), and `ci-result` stands for every job as the
one required check.

## Branch and PR conventions

- Branch names: `feat/<short-description>`, `fix/<short-description>`, `chore/<short-description>`.
- Keep PRs focused; one logical change per PR.
- PR titles are short and in the imperative mood: _Add digest refresh endpoint_, _Fix service
  restart error handling_. The release notes list pull requests by title.
- All CI checks must pass before merge.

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
[AGENTS.md](AGENTS.md#commit-messages) for the table, and [`docs/release.md`](docs/release.md) for
how a release is cut.

Pull requests are merged with merge commits; squash and rebase merging are disabled. Every commit
therefore lands on `main` as it is, so each one needs a correct type and scope, not just the pull
request as a whole.

## Verification

After any change to the Docker integration path, verify against a live Docker daemon:

```bash
make go-test-integration
```

Integration tests require a running Docker daemon and carry `//go:build integration`.
