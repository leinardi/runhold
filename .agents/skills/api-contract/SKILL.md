---
name: api-contract
description: >
  Spec-first workflow for runhold's REST API: edit api/openapi.yaml first, add the route to the
  route table (http/router/table.rs) in the right auth group, regenerate
  web/src/api/types.gen.ts with make api-types, and follow handler conventions (api::common
  error codes, {items,total} list envelope, metadata-only secrets). Route parity, response
  validation (the contract crate) and TS-type drift are test-enforced. Use when adding or
  changing a route, response schema, or error code, or touching api/openapi.yaml,
  crates/runhold-controller/src/api/**, crates/runhold-controller/src/http/router/**, contract/,
  or web/src/api/*.
---

# API Contract — runhold

`api/openapi.yaml` is the contract. REST and OpenAPI 3.1, served by the Rust controller's route
table, with the WebSocket event stream at `/api/stream/events`. Paths are under
`crates/runhold-controller/src/` unless they name another root.

---

## 1. Spec-first order

1. Edit `api/openapi.yaml` (paths, schemas, error responses).
2. Implement or adjust the handler in `api/<resource>.rs` (or its module directory) and add the
   route to `http/router/table.rs` in the right group: `Public`, `Protected` (any authenticated
   caller), `Admin` (`rbac` with `Role::Admin`) or `Ticket` (a WebSocket route spending a ticket).
   The route's `Handler` variant is dispatched in `http/router/dispatch.rs`.
3. `make api-types` regenerates `web/src/api/types.gen.ts` (never hand-edit; the
   `api-types-generate` pre-commit hook fails on drift).
4. Update the `web/src/api/` resource module.
5. Run `make verify-rust` (route and response parity) and `make verify-web`. On a failure, fix
   the spec or the handler, never the test, and re-run until both are green.

## 2. Parity is test-enforced

- **Routes, both ways:** `http/router/tests.rs` checks the route table against
  `api/openapi.yaml`: every row of the table has a spec operation and every spec operation a row.
  A handler without a spec entry fails the build.
- **Responses:** the `contract` crate (`contract/`) validates every answer the router tests
  receive and every answer the black-box suite reads (`make rust-test-integration`) against the
  spec's schemas with `jsonschema`; `http/router/tests/openapi.rs` also refuses a key a schema does
  not declare. The answers the router gives itself (the JSON 404 and 405, the
  SPA, hyper's 400 and 431) are named tables in `contract/src/`, never added to the spec.

## 3. Handler conventions

- Response types are handler-local structs with `#[derive(Serialize)]` and
  `#[serde(rename_all = "camelCase")]` (`secretId`, not `secret_id`); see `api/secrets.rs`.
- Every error body goes through `api::common` with a stable snake_case code (`no_agent`,
  `no_output`); no ad-hoc error JSON. The full helper list is in the *Reuse before writing*
  section (§2) of `rust-style-guide`.
- List endpoints return `{ "items": [...], "total": n }` (`api::common::list`).
- Secrets and configs: **metadata only**; values are never serialized.

## 4. Frontend side

- `web/src/api/` modules type against `types.gen.ts` (`components["schemas"][…]`).
- Data fetching via TanStack Query; mutations live in `web/src/api/mutations.ts`.

---

## Checklist

- [ ] `api/openapi.yaml` updated first; route in `http/router/table.rs` in the right group
- [ ] `make api-types` run; `types.gen.ts` not hand-edited
- [ ] `api::common` helpers used; stable error codes; list envelope `{items,total}`
- [ ] `make verify-rust` (parity and response validation) and `make verify-web` green
