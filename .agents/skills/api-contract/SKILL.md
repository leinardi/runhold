---
name: api-contract
description: >
  Spec-first workflow for runhold's REST API: edit api/openapi.yaml first, register
  the route in the right auth group, regenerate web/src/api/types.gen.ts with
  make api-types, and follow handler conventions (apierr error codes, {items,total}
  list envelope, metadata-only secrets). Route/response parity and TS-type drift are
  test-enforced. Use when adding or changing a route, response schema, or error
  code, or touching api/openapi.yaml, internal/api/*, or web/src/api/*.
---

# API Contract — runhold

`api/openapi.yaml` is the contract. REST + OpenAPI 3, chi router, WS event stream at
`/api/stream/events`.

---

## 1. Spec-first order

1. Edit `api/openapi.yaml` (paths, schemas, error responses).
2. Implement/adjust the handler in `internal/api/<resource>/` and register the route in
   `internal/server/router.go` (correct auth group: public / protected / admin).
3. `make api-types` → regenerates `web/src/api/types.gen.ts` (never hand-edit; the
   `api-types-generate` pre-commit hook + CI fail on drift).
4. Update the `web/src/api/` resource module.
5. Run `make verify-go` (route/response parity tests) and `make verify-web`. On a failure, fix the
   spec or the handler, never the test, and re-run until both are green.

## 2. Parity is test-enforced

- `internal/server/openapi_route_test.go` — every registered route must exist in the spec
  and vice versa. Adding a handler without a spec entry fails the build.
- `internal/server/openapi_response_test.go` — live responses are validated against spec
  schemas (kin-openapi).

## 3. Handler conventions

- Response structs are handler-local `<thing>JSON` types with camelCase tags
  (`secretJSON`, `json:"secretId"`) — see `internal/api/secrets/handler.go`.
- Every error body goes through `internal/api/apierr` with a stable snake_case code
  (`no_agent`, `no_output`); no ad-hoc error JSON. The full helper list is in the *Reuse before
  writing* section (§16) of `go-style-guide`.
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
