# Labels

[Feature index](README.md) / Labels

This is the canonical label catalog for Runhold. All other docs that reference Runhold labels link
here.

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

The label and the reference are read in this order, and the first that applies wins:

1. A digest-pinned reference (`image@sha256:…`, with or without a tag) is pinned: it names one
   immutable manifest, so there is nothing for any label to refresh it to.
2. `runhold.update=disabled` reads as **monitor**, and its decision is **skipped**, even on a
   semver-pinned tag such as `app:1.2.3`: the operator opted the service out, and the tag is not
   the reason it stays put.
3. A semver-pinned tag reads as **semver pinned**, and outranks `monitor-only` and
   `digest-refresh`.
4. `monitor-only` and `digest-refresh` apply to any other tag.

## Scope Label

`runhold.scope` assigns a service to a named maintenance scope, allowing different schedules per
group:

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
  runhold.description: "Internal reverse proxy" # human-readable note
```

There is no `runhold.notifications`. Notification routing is owned by controller configuration
([Notifications](notifications.md)), which is where the routes, their matches and their sinks are
defined; a per-resource opt-in label would be a second place to say the same thing, with no
specified meaning when the two disagreed. The label was listed in this catalog through v0.6 and
never had semantics; it is removed as of v0.7 rather than left as a value Runhold silently ignores.

### `runhold.group` and `runhold.description` (v0.7+)

Both are **surfaced read-only**: Runhold displays them and never writes them. Assigning a workload
to a different group, or rewording its description, is an edit to the declaration and therefore an
IaC change — see [Guiding principles](principles.md).

| Label | Meaning | Where it appears |
| --- | --- | --- |
| `runhold.group` | A grouping an operator declared. Opaque to Runhold: any value is as valid as any other, and it carries no behaviour of its own — in particular it is not `runhold.scope`, which maintenance jobs match on. | Tag on the workload card, identity row on workload detail, and a group row in the Workloads filter bar (`GET /api/workloads?group=`, exact match, server-side). |
| `runhold.description` | Free prose describing the workload. Never parsed, matched, or acted on. | Shown verbatim under the workload name on workload detail. |

A resource that sets neither is not in a group named `""` and has no empty description: the API
omits both fields rather than sending blanks.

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

## Labels Runhold Reads but Never Writes

Some labels belong to the tooling that deployed a resource. Runhold reads them and never writes
them:

- `com.docker.stack.namespace` — the stack a Swarm resource belongs to.
- `com.docker.stack.image` — the image reference a stack file declared, before `docker stack
  deploy` pinned the resolved digest into the service spec. It is the service's declared reference
  when it names no digest and names the image the spec runs ([Image intelligence
  §9.3](images.md#93-digest-pinned-images)).
- `com.docker.compose.*` — the Compose project and service a container belongs to.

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
- Manual remove/prune actions may override the label only when the actor has the `admin` role and
  confirms via the dangerous-action preflight; the override produces a `prune.protect_override`
  audit event.
- The override never edits IaC; removing the label permanently is an IaC change.

## Related

- [Image intelligence](images.md)
- [Maintenance](maintenance.md)
- [Guiding principles](principles.md)
