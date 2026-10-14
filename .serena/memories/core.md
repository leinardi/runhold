# runhold — Core

Two Go binaries in `cmd/` plus an embedded Vue SPA. Implementation is well underway —
inventory, agent transport, log streaming, runtime actions, audit, and auth are built.
Per-feature status: `docs/STATUS.md` (check it before assuming a feature exists or not).

## Source map

```
cmd/controller/main.go    controller entrypoint (config, db, server wiring)
cmd/agent/main.go         agent entrypoint (collector, executor, logstream, transport)
internal/api/<resource>/  HTTP handlers per resource; apierr (errors); stream (browser WS)
internal/auth/            identity, localadmin, agenttoken, apitoken, rbac, reverseproxy
internal/audit/           audit events — every mutating action records one
internal/db/              goose migrations + sqlc queries; sqlcgen/ is GENERATED, never edit
internal/dockerclient/    SOLE Docker SDK boundary (depguard-enforced; collector read-only exception)
internal/transport/       wire (JSON message types), hub (controller side), agent (agent side)
internal/dispatcher/      routes controller→agent action requests over the hub
internal/eventbus/        in-process pub-sub (inventory, audit, log events)
internal/agent/           collector (inventory), executor (actions), logstream (logs)
internal/agentstate/      persists agent enrolled identity (agent_id + token)
internal/server/          chi router, middleware, SPA serving
internal/config/          koanf config (YAML + RUNHOLD_* env)
internal/logger/          slog wrapper — only place logging is configured
internal/testenv/         integration-test cluster provisioning (DinD / Multipass)
test/integration/         //go:build integration tests against live Docker
api/openapi.yaml          public API contract (REST + OpenAPI 3)
web/                      Vue 3 SPA; src/api/types.gen.ts GENERATED from openapi.yaml
web/embed.go              go:embed of web/dist into controller
deployments/docker/       agent.Dockerfile, controller.Dockerfile
.mk/                      Makefile snippets (make-common incl. web and parity + local: run, sqlc, docs, integration)
```

## Key invariants

- IaC safety: never edit service specs, Compose files, image tags, env vars, mounts, labels,
  networks, secrets, configs.
- Every mutating action → audit event.
- Persistence must go through explicit interface (sqlc-generated) — no inline raw SQL.
- Never log/store/export secret values, registry credentials, or terminal session contents.
- Docker SDK (`github.com/docker/docker/…` and `github.com/moby/moby/…`) importable only by
  `internal/dockerclient`, `internal/agent/collector`, and test infra (`internal/testenv`,
  `test/integration`) — depguard.

## Docs

`docs/features/` has the full product spec. Key files:

- `architecture.md` — transport, deployment modes
- `technical-stack/decisions.md` — LOCKED decisions: REST+OpenAPI via chi (ConnectRPC rejected),
  goose, sqlc, reverse agent connectivity, agent tokens (mTLS deferred to v0.8)
- `technical-stack/testing.md` — test tiers
- `open-questions.md` — product open questions
- `roadmap.md` — versioned roadmap
- `docs/features/{principles.md,product.md,ui,observability}` are SYMLINKS into
  `docs/design_system/features/`

## Related memories

- Build/test commands: `mem:suggested_commands`
- Lint/style rules: `mem:conventions`
- Task completion: `mem:task_completion`
- Tech stack details: `mem:tech_stack`
