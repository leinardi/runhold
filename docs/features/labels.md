# Labels

[Feature index](README.md) / Labels

This is the canonical label catalog for DriftLock. All other docs that reference DriftLock labels link here.

## Recommended Labels

```yaml
labels:
  driftlock.managed: "true"
  driftlock.update: "digest-refresh"
```

## Update Policy Label

`driftlock.update` controls what DriftLock may do with a service's image:

```text
driftlock.update=digest-refresh
  Eligible for same-reference image digest refresh.

driftlock.update=monitor-only
  Show status and release info, but never update.

driftlock.update=disabled
  Ignore for update and image checks.
```

## Scope Label

`driftlock.scope` assigns a service to a named maintenance scope, allowing different schedules per group:

```yaml
labels:
  driftlock.scope: "core"
```

Scope values are user-defined and matched by maintenance job configuration.

## Optional Labels

```yaml
labels:
  driftlock.declared-image: "dhi.io/traefik:3"   # override for digest comparison
  driftlock.release-check: "semver"               # release detection strategy
  driftlock.group: "edge"                         # logical grouping (UI only)
  driftlock.prune.protect: "true"                 # block prune/remove actions
  driftlock.notifications: "true"                 # per-resource notification opt-in
  driftlock.description: "Internal reverse proxy" # human-readable note
```

## Label Policy

Labels are optional but strongly recommended for explicit policy.

Without labels:

- DriftLock can still observe resources.
- DriftLock can infer update eligibility, but should surface confidence warnings.
- Scheduled digest refresh requires explicit opt-in by default.

With labels:

- Scheduled behavior is deterministic.
- The UI can explain why a service is eligible or skipped.
- Users define policy from IaC; DriftLock reads and enforces it.

Protection labels such as `driftlock.prune.protect=true` enforce the following rules:

- Scheduled prune and scheduled digest refresh never override `driftlock.prune.protect=true`.
- Manual remove/prune actions may override the label only when the actor has the `admin` role and confirms via the dangerous-action preflight; the
  override produces a `prune.protect_override` audit event.
- The override never edits IaC; removing the label permanently is an IaC change.

## Related

- [Image intelligence](images.md)
- [Maintenance](maintenance.md)
- [Guiding principles](principles.md)
