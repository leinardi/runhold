# Labels

[Feature index](README.md) / Labels

## 14. Labels

### 14.1 Recommended Labels

```yaml
labels:
  driftlock.managed: "true"
  driftlock.update: "digest-refresh"
```

### 14.2 Optional Labels

```yaml
labels:
  driftlock.declared-image: "dhi.io/traefik:3"
  driftlock.release-check: "semver"
  driftlock.group: "edge"
  driftlock.prune.protect: "true"
  driftlock.description: "Internal reverse proxy"
```

### 14.3 Label Policy

Labels should be optional but useful.

Without labels:

- DriftLock can still observe resources.
- DriftLock can infer update eligibility.
- Scheduled digest refresh should probably require explicit opt-in, at least by default.

With labels:

- Scheduled behavior is deterministic.
- The UI can explain why a service is eligible or skipped.
- Users can define policy from IaC.

Scope labels should be used for maintenance selection only. Protection labels such as `driftlock.prune.protect=true` should block prune/remove actions
unless explicitly overridden by a stronger, audited policy.

## Related

- [Image policy labels](images.md#94-image-policy-labels)
- [Scoped maintenance policies](maintenance.md#108-scoped-maintenance-policies)
- [Guiding principles](principles.md)
