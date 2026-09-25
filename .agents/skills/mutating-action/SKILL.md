---
name: mutating-action
description: >
  Checklist for adding or changing any Runhold mutating action — new POST/DELETE
  endpoint, new wire action, new internal/dockerclient mutation. Covers RBAC, audit,
  IaC-safety review, OpenAPI parity, and blast-radius UX. Apply before writing the code.
---

# Mutating Action — runhold

Every mutating action must satisfy five contracts: **RBAC**, **audit**, **IaC safety**,
**API parity**, **blast-radius UX**. Pre-commit and tests enforce some — not all.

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
- **Audit is automatic only through `dispatcher.Run`.** A mutation that bypasses the
  dispatcher must call `audit.Auditor.Record` explicitly — both outcomes, success and failure.
  The one exception is a controller-local mutation whose audit row shares a transaction with the
  state change: there a rollback leaves nothing to account for, so no failure row is written. See
  `go-style-guide` §18 for the four mutation classes and which shape each one owes.

## 2. RBAC

Register the route inside the admin group in `internal/server/server.go`
(`adminRouter` with `rbac.RequireRole(identity.RoleAdmin)`). Viewer-level mutating routes
do not exist; if one seems needed, stop and ask.

## 3. IaC-safety review (the core invariant)

Allowed runtime mutations: **restart, stop, remove, prune, same-reference digest refresh**.

Never write to declared deployment intent. Forbidden in any Docker API call: service spec
fields (image tag/name, env, mounts, labels, networks, secrets, configs, replicas, placement,
update config), Compose files, stack definitions. A future digest refresh may call
`ServiceUpdate` **only** with the inspected spec unchanged except the image digest.
depguard blocks Docker SDK imports (`github.com/docker/docker/…` and `github.com/moby/moby/…`) outside
`internal/dockerclient` — do not work around it.

## 4. API contract

- Add the route to `api/openapi.yaml` — `internal/server/openapi_route_test.go` fails on
  any route/spec mismatch; `openapi_response_test.go` validates response shapes.
- Run `make api-types`; wire the frontend call in `web/src/api/mutations.ts` (or the
  resource module).

## 5. Blast-radius UX

Destructive flows use `ConfirmDangerDialog` (`web/src/components/`) and must name the blast
radius and state that IaC is untouched. Copy and edge cases:
`docs/features/ui/actions-and-edge-cases.md`. Empty/error states must never imply IaC authoring.

## 6. Tests

- Unit: handler test with the fake-agent harness (`internal/server/agent_flow_test.go`
  pattern: `newLiveServer` + `enrollTestAgent` + WS responder).
- Audit: add the route to the table in `internal/server/audit_coverage_test.go` — the test
  fails if a mutating spec route is missing from the table.
- Integration: `make go-test-integration` if `dockerclient`/executor changed.

---

## Checklist

- [ ] Route in admin RBAC group
- [ ] Audit event on success and failure (via `dispatcher.Run` or explicit `Record`), or one
      in-transaction row for a controller-local mutation (`go-style-guide` §18(a))
- [ ] No declared-intent field written (see §3 list)
- [ ] `api/openapi.yaml` updated + `make api-types`
- [ ] Blast-radius confirm dialog + copy per spec
- [ ] Row added to `audit_coverage_test.go`; handler + integration tests as applicable
