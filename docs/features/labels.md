# Labels

[Feature index](README.md) / Labels

This is the canonical label catalog for Runhold. All other docs that reference Runhold labels link here.

## Recommended Labels

```yaml
labels:
  runhold.managed: "true"
  runhold.update: "digest-refresh"
```

## Update Policy Label

`runhold.update` controls what Runhold may do with a service's image:

```text
runhold.update=digest-refresh
  Eligible for same-reference image digest refresh.

runhold.update=monitor-only
  Show status and release info, but never update.

runhold.update=disabled
  Ignore for update and image checks.
```

## Scope Label

`runhold.scope` assigns a service to a named maintenance scope, allowing different schedules per group:

```yaml
labels:
  runhold.scope: "core"
```

Scope values are user-defined and matched by maintenance job configuration.

## Optional Labels

```yaml
labels:
  runhold.declared-image: "dhi.io/traefik:3"   # override for digest comparison
  runhold.release-check: "semver"               # release detection strategy
  runhold.group: "edge"                         # logical grouping (UI only)
  runhold.prune.protect: "true"                 # block prune/remove actions
  runhold.notifications: "true"                 # per-resource notification opt-in
  runhold.description: "Internal reverse proxy" # human-readable note
```

### `runhold.release-check` (v0.7+)

| Value | Behaviour |
| --- | --- |
| `semver` (default) | Discover newer releases by reading the repository's tags and comparing them as semantic versions. |
| `off` | Skip release detection for this resource. Its digest checks are unaffected — whether the running tag moved is a separate question. |

Any other value is logged once and treated as `semver`: the label says the operator wants release
detection configured, and answering a typo with silence would look exactly like a repository that
has no newer releases.

Precedence is label > `image.release_check` config > built-in default, and which of the three
applied is reported as the `policySource` of the release status
([Configuration §13.5.1](configuration.md)).

Release detection is informational whatever this label says: Runhold surfaces that a newer version
exists and never changes a tag. A resource with `runhold.update: disabled` reports its release
status as `disabled` too, since that label means "ignore for update and image checks";
`monitor-only` is checked normally.

## Label Policy

Labels are optional but strongly recommended for explicit policy.

Without labels:

- Runhold can still observe resources.
- Runhold can infer update eligibility, but should surface confidence warnings.
- Scheduled digest refresh requires explicit opt-in by default.

With labels:

- Scheduled behavior is deterministic.
- The UI can explain why a service is eligible or skipped.
- Users define policy from IaC; Runhold reads and enforces it.

Protection labels such as `runhold.prune.protect=true` enforce the following rules:

- Scheduled prune and scheduled digest refresh never override `runhold.prune.protect=true`.
- Manual remove/prune actions may override the label only when the actor has the `admin` role and confirms via the dangerous-action preflight; the
  override produces a `prune.protect_override` audit event.
- The override never edits IaC; removing the label permanently is an IaC change.

## Related

- [Image intelligence](images.md)
- [Maintenance](maintenance.md)
- [Guiding principles](principles.md)
