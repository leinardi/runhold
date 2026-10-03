---
name: mutating-action
description: >
  Checklist for adding or changing a runhold mutating action (a POST/DELETE
  endpoint, a wire.ActionType, or an internal/dockerclient mutation). Covers the
  dispatcher.Run flow, the admin RBAC group, audit policy per mutation class, IaC
  safety (no declared-intent writes), OpenAPI parity, blast-radius confirm UX, and
  the audit-coverage test. Use when adding, changing, or reviewing such an action,
  before writing the code.
---

# Mutating Action — runhold

Every mutating action must satisfy five contracts: **RBAC**, **audit**, **IaC safety**,
**API parity**, **blast-radius UX**. Pre-commit and tests enforce some — not all.

Copy this checklist and tick items as you go; the sections below explain each step:

```text
Mutating action:
- [ ] 1. IaC-safety review passed: no declared-intent field written (§3)
- [ ] 2. api/openapi.yaml updated first, then make api-types (§4, api-contract skill)
- [ ] 3. wire.ActionType constant, executor case, dockerclient method (§1)
- [ ] 4. Handler registered in the admin RBAC group (§2)
- [ ] 5. Audit shape matches the mutation class; row added to audit_coverage_test.go (§1, §6)
- [ ] 6. Blast-radius confirm dialog and copy per spec (§5)
- [ ] 7. Handler test, plus integration test if dockerclient or executor changed (§6)
- [ ] 8. Verify loop green
```

Verify loop: run `make verify-go`, plus `make go-test-integration` (Docker required) when
`internal/dockerclient/**`, `internal/agent/**` or `internal/transport/**` changed, and
`make verify-web` for the frontend half. Fix and re-run until all are green.

---

## 1. Action flow (follow the existing shape)

```text
HTTP handler (internal/api/<resource>/actions.go)
  → dispatcher.Run (internal/dispatcher) — writes the audit event, success AND failure
    → hub → agent → executor (internal/agent/executor) — switch on wire.ActionType
      → dockerclient (internal/dockerclient/actions.go) — the only Docker SDK call site
```

- New action = new `wire.ActionType` constant (`internal/transport/wire/wire_actions.go`),
  a `case` in `internal/agent/executor`, a method in `internal/dockerclient`, a handler
  calling `dispatcher.Run` with `Action`, `TargetID`, `TargetType` (`audit.Target*`),
  `TargetName`. Copy the pattern from `internal/api/services/actions.go` `Restart`.
- Reuse the shared halves instead of hand-copying them: network / volume / config / secret
  removal goes through `internal/api/resourceremove`, container / service removal through
  `internal/api/removedispatch`; an action that answers its client before the agent does uses
  `dispatcher.Begin`, then `Wait` (copy `internal/api/workloads/refresh.go`). The *Reuse before
  writing* section (§16) of `go-style-guide` lists the rest.
- **Audit is automatic only through `dispatcher.Run`.** A mutation that bypasses the
  dispatcher must call `audit.Auditor.Record` explicitly — both outcomes, success and failure.
  The one exception is a controller-local mutation whose audit row shares a transaction with the
  state change: there a rollback leaves nothing to account for, so no failure row is written. See
  `go-style-guide` §18 for the four mutation classes and which shape each one owes.

## 2. RBAC

Register the route inside the admin group in `internal/server/router.go`
(`adminRouter` with `rbac.RequireRole(identity.RoleAdmin)`). Viewer-level mutating routes
do not exist; if one seems needed, stop and ask.

## 3. IaC-safety review (the core invariant)

Allowed runtime mutations: **restart, stop, remove, prune, same-reference digest refresh**.

Never write to declared deployment intent. Forbidden in any Docker API call: service spec
fields (image tag/name, env, mounts, labels, networks, secrets, configs, replicas, placement,
update config), Compose files, stack definitions. `ServiceUpdate` is called **only** with the
inspected spec unchanged except `TaskTemplate.ForceUpdate` (`RestartService`) or the image digest
(`RefreshServiceImageDigest`, the same-reference digest refresh).
depguard blocks Docker SDK imports (`github.com/docker/docker/…` and `github.com/moby/moby/…`) outside
`internal/dockerclient` — do not work around it.

## 4. API contract

Spec first — follow the `api-contract` skill:

- Add the route to `api/openapi.yaml` — `internal/server/openapi_route_test.go` fails on
  any route/spec mismatch; `openapi_response_test.go` validates response shapes.
- Run `make api-types`; wire the frontend call in `web/src/api/mutations.ts` (or the
  resource module).

## 5. Blast-radius UX

Confirmations use the one alert dialog shell, `ConfirmDialog` (`web/src/components/confirm/`),
usually through a per-action wrapper beside it; destructive flows must name the blast radius in its
preflight or steps and state that IaC is untouched (its scope line). Copy and edge cases:
`docs/features/ui/actions-and-edge-cases.md`. Empty/error states must never imply IaC authoring.

## 6. Tests

- Unit: handler test with the fake-agent harness (`internal/server/agent_flow_test.go`
  pattern: `newLiveServer` + `enrollTestAgent` + WS responder).
- Audit: add the route to the table in `internal/server/audit_coverage_test.go` — the test
  fails if a mutating spec route is missing from the table. For a controller-local mutation the
  audit is one in-transaction row (`go-style-guide` §18(a)), not a success and a failure row.
- Integration: `make go-test-integration` if `dockerclient`/executor changed.
