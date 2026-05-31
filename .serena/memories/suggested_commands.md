# driftlock — Suggested Commands

## Build & test

```bash
make go-build              # build controller + agent → dist/
make go-test               # go test -race ./...
make go-vet
make go-tidy               # go mod tidy + verify
make go-test-integration   # integration tests (//go:build integration), needs Docker
make go-test-integration-vm  # integration tests with DRIFTLOCK_TEST_PROVIDER=multipass
make sweep-test-leaks      # GC leaked DinD containers/VMs from prior panics
```

## Lint / format

```bash
make check        # pre-commit on all files
make check-stage  # pre-commit on staging area only
```

## Docker

```bash
make docker-build           # build both images
make docker-run-controller
make docker-run-agent
```

## Integration test env vars

```
DRIFTLOCK_TEST_PROVIDER=dind|multipass   (default: dind)
DRIFTLOCK_TEST_MANAGERS=1                (default: 1)
DRIFTLOCK_TEST_WORKERS=2                 (default: 2)
DRIFTLOCK_TEST_KEEP_ON_FAILURE=true      (default: false)
DRIFTLOCK_TEST_BINARY=<abs path>         (set by make; must be absolute)
```

## Multipass (macOS/Linux)

```bash
brew install multipass          # macOS
sudo snap install multipass     # Linux
```
