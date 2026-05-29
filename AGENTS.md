# AGENTS.md

## What this is

**Driftlock** is an IaC-safe Docker Swarm and Compose runtime console. It observes runtime
state, supports safe interventions (restart, remove, terminal, logs), refreshes image digests
without changing declared image references, and runs scheduled maintenance (digest refresh,
node prune). It deliberately does not author or modify service/stack definitions.

See [`docs/driftlock_features.md`](docs/driftlock_features.md) for the full product
specification and architecture.

## Components

Two Go binaries:

- **controller** (`cmd/controller/`) — web UI, public API, authentication, cluster inventory,
  scheduler, registry digest checks, release detection, notifications, audit log.
- **agent** (`cmd/agent/`) — runs on each Docker node, connects to the local Docker Engine
  socket. Handles local container inspection, logs, exec/terminal, prune, and Docker events.

> **Bootstrap stage:** both binaries are currently stub `main.go` files. Real implementation
> has not started.

## Common commands

Build / test / vet — uses Make wrappers around `go`:

```bash
make go-build              # builds controller and agent binaries into ./dist/
make go-test               # go test -race ./...
make go-vet
make go-tidy               # go mod tidy + go mod verify
make check                 # pre-commit on all files
make check-stage           # pre-commit on staging area only
make docker-build          # builds both container images
make docker-run-controller # runs controller container locally
make docker-run-agent      # runs agent container locally (mounts Docker socket)
```

The Makefile pulls shared snippets from `leinardi/make-common@v1` into `.mk/` on first run. To refresh: `make mk-common-update`.

## Architecture

- Controller ↔ Agent communication: authenticated (mTLS or agent tokens).
- Connectivity models: direct (controller → agent) or reverse (agent dials out to controller).
- Database: SQLite initially, optional Postgres later.
- Frontend: React + TypeScript (TanStack Router/Query/Table, xterm.js).

See `docs/driftlock_features.md` §4 for the full architecture section.

## IaC safety constraint

Driftlock may change runtime state but must not change declared deployment intent.
This is the core invariant. It must not edit service specs, Compose files, image tags,
environment variables, mounts, labels, networks, secrets, or configs.
