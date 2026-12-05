---
name: mutating-action
description: >
  Checklist for adding or changing a runhold mutating action (a POST/DELETE endpoint, a wire
  ActionType, or a runhold-docker operation). Covers the Dispatcher::run flow, the Admin route
  group, audit policy per mutation class, IaC safety (no declared-intent writes, the reviewed
  disallowed_methods expects in runhold-docker), OpenAPI parity, blast-radius confirm UX, and the
  audit-coverage test. Use when adding, changing, or reviewing such an action, before writing
  the code.
---

# Mutating Action — runhold

Every mutating action must satisfy five contracts: **RBAC**, **audit**, **IaC safety**,
**API parity**, **blast-radius UX**. Pre-commit and tests enforce some, not all. Controller paths
are under `crates/runhold-controller/src/`.

Copy this checklist and tick items as you go; the sections below explain each step:

```text
Mutating action:
- [ ] 1. IaC-safety review passed: no declared-intent field written (§3)
- [ ] 2. api/openapi.yaml updated first, then make api-types (§4, api-contract skill)
- [ ] 3. ActionType variant, agent executor arm, runhold-docker operation (§1)
- [ ] 4. Route in the Admin group of http/router/table.rs (§2)
- [ ] 5. Audit shape matches the mutation class; row in the audit-coverage test (§1, §6)
- [ ] 6. Blast-radius confirm dialog and copy per spec (§5)
- [ ] 7. Handler test, plus an integration test if runhold-docker or the agent changed (§6)
- [ ] 8. Verify loop green
```

Verify loop: run `make verify-rust`, plus `make rust-test-integration` (Docker required) when
`crates/runhold-docker/**`, `crates/runhold-agent/**` or the agent hub (`hub/**`) changed, and
`make verify-web` for the frontend half. Fix and re-run until all are green.

---

## 1. Action flow (follow the existing shape)

```text
HTTP handler (api/<resource>/actions.rs)
  → Dispatcher::run (dispatcher.rs): intent, dispatch, settle, one audit row
    → hub → agent → executor (crates/runhold-agent/src/executor.rs): a match on ActionType
      → runhold-docker (crates/runhold-docker/src/ops.rs, prune.rs): the only Docker mutations
```

- A new action is a new `ActionType` variant (`crates/runhold-protocol/src/wire/mod.rs`), an arm in
  the agent's `ActionExecutor` (`dispatch`), an operation in `runhold-docker`, and a handler calling
  `Dispatcher::run` with its `Options` (the action, the target's ID, type and name). Copy the
  pattern from `api/services/actions.rs` `restart`.
- Reuse the shared halves instead of hand-copying them: every removal goes through
  `api::common::removal`; an action that answers its client before the agent does uses
  `Dispatcher::begin`, then the operation's `wait` (copy `api/workloads/refresh.rs`). The
  *Reuse before writing* section (§2) of `rust-style-guide` lists the rest.
- **Audit is automatic only through the dispatcher.** A mutation that bypasses it must call
  `Auditor::record` explicitly, for both outcomes, success and failure. The one exception is a
  controller-local mutation whose audit row shares a transaction with the state change: there a
  rollback leaves nothing to account for, so no failure row is written. See `rust-style-guide` §4
  for the four mutation classes and which shape each one owes.

## 2. RBAC

Add the route to `http/router/table.rs` in the `Admin` group (the role check
`auth::rbac`, `Role::Admin`). Viewer-level mutating routes do not exist; if one seems needed,
stop and ask.

## 3. IaC-safety review (the core invariant)

Allowed runtime mutations: **restart, stop, remove, prune, same-reference digest refresh**.

Never write to declared deployment intent. Forbidden in any Docker API call: service spec fields
(image tag or name, env, mounts, labels, networks, secrets, configs, replicas, placement, update
config), Compose files, stack definitions. A service update is sent **only** as the raw JSON
inspect→update round trip, the inspected spec unchanged except `TaskTemplate.ForceUpdate`
(`Client::restart_service`) or the image digest (`Client::refresh_service_image_digest`, the
same-reference digest refresh), so no typed spec can drop an unknown field.

The lint boundary enforces the review
([`docs/features/technical-stack/rust.md`](../../../docs/features/technical-stack/rust.md#lint-boundary)):

- only `runhold-docker` and `testenv` depend on the Docker SDK crates (`deny-shipped-*.toml`,
  `meta/tests/docker_boundary.rs`);
- in `runhold-docker`, every bollard call that changes Docker state is a `disallowed-methods`
  entry in its `clippy.toml`, and each operation that sends a change carries one
  `#[expect(clippy::disallowed_methods, reason = "IaC-reviewed: …")]` whose reason says what it
  changes and why that is runtime state, not declared intent;
- `meta/tests/docker_boundary.rs` keeps the change methods to `ops.rs` and `prune.rs`.

Do not work around any of them. A new expect is the review: write its reason against this section.

## 4. API contract

Spec first; follow the `api-contract` skill:

- Add the route to `api/openapi.yaml`: the route-table parity test (`http/router/tests.rs`) fails
  on any route or spec mismatch, and the `contract` crate validates the response shapes.
- Run `make api-types`; wire the frontend call in `web/src/api/mutations.ts` (or the resource
  module).

## 5. Blast-radius UX

Confirmations use the one alert dialog shell, `ConfirmDialog` (`web/src/components/confirm/`),
usually through a per-action wrapper beside it; destructive flows must name the blast radius in its
preflight or steps and state that IaC is untouched (its scope line). Copy and edge cases:
`docs/features/ui/actions-and-edge-cases.md`. Empty and error states must never imply IaC
authoring.

## 6. Tests

- Unit: a handler test with `api::testing` (the dispatcher, the answer stand-ins, the auditors of
  `api::testing::actions`), and the route end to end through `http/router/tests/agent_flow.rs`'s
  `Live` server with an enrolled agent.
- Audit: add the route to `http/router/tests/audit_coverage.rs`, which fails if a mutating spec
  route is neither covered nor exempt with a reason. For a controller-local mutation the audit is
  one in-transaction row (`rust-style-guide` §4(a)), not a success and a failure row.
- Integration: `make rust-test-integration` if `runhold-docker` or the agent's executor changed.
