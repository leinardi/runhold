---
name: api-contract
description: >
  Spec-first workflow for DriftLock's public REST API. Apply when touching
  api/openapi.yaml, any internal/api/* handler, or web/src/api/* modules.
  Route/response parity and TS-type drift are test-enforced — edit the spec first.
---

# API Contract — driftlock

`api/openapi.yaml` is the contract. REST + OpenAPI 3, chi router, WS event stream at
`/api/stream/events`. ConnectRPC/GraphQL rejected (locked decision).

---

## 1. Spec-first order

1. Edit `api/openapi.yaml` (paths, schemas, error responses).
2. Implement/adjust the handler in `internal/api/<resource>/` and register the route in
   `internal/server/server.go` (correct auth group: public / protected / admin).
3. `make api-types` → regenerates `web/src/api/types.gen.ts` (never hand-edit; the
   `api-types-generate` pre-commit hook + CI fail on drift).
4. Update the `web/src/api/` resource module.

## 2. Parity is test-enforced

- `internal/server/openapi_route_test.go` — every registered route must exist in the spec
  and vice versa. Adding a handler without a spec entry fails the build.
- `internal/server/openapi_response_test.go` — live responses are validated against spec
  schemas (kin-openapi).

## 3. Handler conventions

- Response structs are handler-local `<thing>JSON` types with camelCase tags
  (`secretJSON`, `json:"secretId"`) — see `internal/api/secrets/handler.go`.
- Errors via `internal/api/apierr`: `WriteNotFound`, `WriteUnauthenticated`,
  `WriteForbidden`, `WriteInternal(resp, action, err)`,
  `WriteError(resp, status, code, message)`. Stable snake_case `code` strings
  (`no_agent`, `no_output`). No ad-hoc error JSON.
- List endpoints return `{ "items": [...], "total": n }`.
- Secrets/configs: **metadata only** — values are never serialized.

## 4. Frontend side

- `web/src/api/` modules type against `types.gen.ts` (`components["schemas"][…]`).
- Data fetching via TanStack Query; mutations live in `web/src/api/mutations.ts`.

---

## Checklist

- [ ] `api/openapi.yaml` updated first; route registered in the right auth group
- [ ] `make api-types` run; `types.gen.ts` not hand-edited
- [ ] `apierr` helpers used; stable error codes; list envelope `{items,total}`
- [ ] `make verify-go` (parity tests) + `make verify-web` green
