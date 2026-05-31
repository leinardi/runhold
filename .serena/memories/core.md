# driftlock — Core

Two Go binaries in `cmd/`: `controller` (web UI, API, scheduler, registry, audit log) and `agent` (per-node Docker socket handler). Both are stub `main.go` files — real implementation has NOT started.

## Source map

```
cmd/controller/main.go    controller stub
cmd/agent/main.go         agent stub
deployments/docker/       agent.Dockerfile, controller.Dockerfile
docs/features/            full product spec (see below)
.mk/                      Makefile snippets (make-common + local)
scripts/                  bootstrap-mk-common.sh only
```

No `internal/`, `test/`, `testdata/`, or external deps yet. `go.sum` absent.

## Key invariants

- IaC safety: never edit service specs, Compose files, image tags, env vars, mounts, labels, networks, secrets, configs.
- Every mutating action → audit event.
- Persistence must go through explicit interface (sqlc-generated or similar) — no inline raw SQL.
- Never log/store/export secret values, registry credentials, or terminal session contents.

## Docs

`docs/features/` has full product spec. Key files:

- `architecture.md` — transport (mTLS/token over HTTP + WebSocket for streaming), deployment modes
- `technical-stack/testing.md` — planned test tiers
- `technical-stack/decisions.md` — open decisions (REST vs ConnectRPC, agent protocol, mTLS details — all TBD)
- `open-questions.md` — product open questions
- `roadmap.md` — versioned roadmap

## Related memories

- Build/test commands: `mem:suggested_commands`
- Lint/style rules: `mem:conventions`
- Task completion: `mem:task_completion`
- Tech stack details: `mem:tech_stack`
