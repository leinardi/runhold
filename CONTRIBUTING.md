# Contributing

> **Note:** driftlock is in early bootstrap. Expect significant structural churn.

## Prerequisites

- Go 1.26+
- Docker (for building container images and running integration tests)
- [`pre-commit`](https://pre-commit.com/) — install hooks once with `make pre-commit-install`

## Building

```bash
make go-build        # builds controller and agent binaries into ./dist/
make docker-build    # builds multi-arch container images for both binaries
```

## Testing

```bash
make go-test         # go test -race ./...
```

## Linting

```bash
make check           # runs the full pre-commit suite (golangci-lint, hadolint, shellcheck, etc.)
make check-stage     # same, but only on staged files
```

CI runs the same checks on every pull request via `golangci-lint-full` in `.github/workflows/ci.yaml`.

## Branch and PR conventions

- Branch names: `feat/<short-description>`, `fix/<short-description>`, `chore/<short-description>`.
- Keep PRs focused; one logical change per PR.
- PR titles should be short and in the imperative mood: _Add digest refresh endpoint_, _Fix service restart error handling_.
- All CI checks must pass before merge.

## Commit messages

No conventional-commit prefix is required. Start with a capitalized verb in the imperative mood:

```
Add image digest resolver for Swarm services
Fix agent heartbeat timeout handling
Replace manual JSON marshalling with encoding/json
```

## Verification

After any change to the Docker integration path, verify against a live Docker daemon:

```bash
make go-test-integration
```

Integration tests require a running Docker daemon and carry `//go:build integration`.
