# Edge Cases

[Feature index](README.md) / Edge Cases

## 15. Edge Cases and Heads-Up List

### 15.1 Swarm Resolved Image Strings

Swarm may show an image as `repo:tag@sha256:digest` even when the user originally declared only `repo:tag`.

This makes it difficult to know whether the user intentionally digest-pinned the image.

Recommendation:

- Use robust image parsing.
- Preserve same-reference refresh semantics.
- Support explicit labels for policy.
- Show whether the policy was inferred or explicit.

### 15.2 Swarm Jobs

Swarm has replicated-job and global-job modes in newer Docker versions.

Jobs are not long-running services and should be treated differently.

Recommendation:

- Detect job mode.
- Avoid automatic restart/update behavior unless explicitly enabled.
- Show job history clearly.

### 15.3 Failed Updates and Rollbacks

Runhold should explicitly surface:

- Updating.
- Paused update.
- Completed update.
- Rollback started.
- Rollback completed.
- Rollback paused.
- Failed tasks.

This is one of the key gaps in many generic Docker UIs.

### 15.4 Logging Driver Limitations

If Docker is configured with a logging driver that does not support reading logs through the Docker API, Runhold may not be able to show full logs.

Recommendation:

- Detect and report unsupported drivers where possible.
- Show clear errors instead of empty logs.

### 15.5 Distroless Images and Terminal Access

Many hardened/distroless images have no shell.

Recommendation:

- Try configured shell candidates.
- Allow custom command.
- Show helpful error if no shell exists.
- Do not treat this as a Runhold failure.

### 15.6 Registry Rate Limits

Registry checks can hit rate limits.

Recommendation:

- Cache results.
- Avoid overly frequent checks.
- Support credentials.
- Back off on failures.
- Batch checks by registry.

Implemented (v0.7): `internal/registry/throttle.go` records a backoff on every `429`, honoring
`Retry-After` in either form and otherwise waiting 30 s doubled per consecutive `429`, capped at
30 minutes; a host in backoff is refused before a request is made, with `ErrHostBackoff` wrapping
`ErrRateLimited` so the failure keeps the `rate_limited` class of §9.9. Backoff is keyed by
**(host, operation class)** — `manifests` for digest resolution, `tags` for release-detection tag
listing — so a registry that rate-limits Runhold for listing tags never refuses the digest
resolution a same-reference refresh performs immediately before applying it. Only a success on the
class's own endpoint clears a backoff, and only one recorded before that request started, so a slow
request cannot erase a newer backoff; both sides are timestamps, so the rule holds across a
controller restart once the store is database-backed. Batch-by-registry is a per-host concurrency
gate of 2 shared by both classes, taken per request rather than per operation so a long tag listing
never occupies a host's capacity for the whole listing. A backoff remains a per-image outcome and
never aborts a run (§9.10.3).

### 15.7 Private Registries

Private registries may require credentials and may behave differently.

Recommendation:

- Support generic OCI registry auth.
- Store credentials securely.
- Clearly distinguish auth failure from image-not-found.

### 15.8 Compose Update Safety

Compose automated refresh is tricky because Runhold may not know the correct Compose working directory, env files, profiles, or project options.

Decided (v0.6):

- **An explicit `compose_projects` entry in the agent's configuration is the sole identity gate for refresh.** It names the project, its absolute
  working directory, its config and env files, and its profiles. Compose does stamp `com.docker.compose.project.working_dir` and `.config_files` on
  the containers it creates, but those are self-asserted values from an untrusted source; the entry is the only authenticated statement of them, it is
  what grants the agent permission to read those paths, and it carries the env files and profiles no label records.
- **Labels corroborate, never establish.** Preflight requires the container's `com.docker.compose.project` and `com.docker.compose.service` to match
  the configured entry, and refuses on a mismatch. A label alone nominates nothing: anything can set one with `docker run --label`.
- Compose observability and manual container actions need no configuration and are unaffected.
- **Show the command, do not guess at it.** The refresh preflight displays the exact `docker compose … up` argv that will run, and any action that
  removes or recreates a container states that IaC — the Compose files themselves — is what recreates it.
- Without an entry, image status stays informational-only and the refresh action is shown disabled with its reason, rather than guessed at or hidden.
  See [Environments §3.2](environments.md#32-docker-compose).

### 15.9 Prune vs Active Updates

Prune and image refresh can overlap badly.

Recommendation:

- Do not prune while digest refresh is running.
- Do not prune during active service updates by default.
- Add optional force mode only later.

### 15.10 Volume Safety

Volumes may be unused from Docker's perspective but still important.

Recommendation:

- Disable scheduled volume prune by default.
- Require explicit acknowledgement to enable.
- Prefer manual named-volume deletion with confirmation.

### 15.11 Swarm Reconciliation

Directly stopping/removing containers that belong to Swarm services may cause Swarm to recreate them.

Recommendation:

- Detect Swarm-managed containers.
- Warn users.
- Prefer service-level restart/remove actions.

### 15.12 Agent Offline

If an agent is offline, the controller may still know Swarm service state but cannot access node-local logs, terminal, images, or prune.

Recommendation:

- Show degraded state clearly.
- Avoid pretending actions succeeded when agent is unreachable.

### 15.13 Clock and Timezone

Schedulers and logs need consistent time handling.

Recommendation:

- Store timestamps in UTC.
- Display in configured/user timezone.
- Support timezone-aware cron schedules.

## Related

- [Principles](principles.md)
- [Image intelligence](images.md)
- [Maintenance](maintenance.md)
