# Notifications

[Feature index](README.md) / Notifications

## Canonical Event Names

Canonical event identifiers (used in routing config, audit records, and payload `event` field):

```text
digest_refresh.applied        — same-reference digest refresh updated a service/container
digest_refresh.skipped        — no change found during digest refresh
digest_refresh.failed         — digest refresh failed for a service/container
image_scan.completed          — monitor-only scan finished with no failed checks
image_scan.failed             — monitor-only scan finished with one or more failed checks
image_check.stale             — image has had no successful registry check within the staleness threshold
release.major_available       — newer major release detected (informational)
release.minor_patch_available — newer minor/patch release detected (informational)
prune.completed               — prune job finished
prune.threshold_exceeded      — prune reclaimed more than the configured threshold
prune.failed                  — prune job failed
service.update_failed         — Swarm service update failed
service.rolled_back           — Swarm service rolled back automatically
agent.offline                 — agent not seen for longer than the flap-suppression window
node.unhealthy                — node reported degraded status
```

Maintenance jobs emit events referencing these names. See [Maintenance](maintenance.md) for per-job notification config.

All 15 names above are registered (valid in `notifications.routes[].match.event`). Emitters exist
for every event with a runtime signal today: `digest_refresh.*`, `image_scan.*`, `image_check.stale`,
`prune.*`, `agent.offline`, `node.unhealthy`, `service.update_failed`, `service.rolled_back` (v0.5).
`release.*` have no emitter until v0.7; routes referencing them are accepted but will simply never
fire until then. `image_scan.failed` and `image_check.stale` landed in v0.6 Phase 1, closing the
silent-failure hazard described in
[Image Intelligence §9.10](images.md#910-credential-resolution-and-silent-failure-hazards): a scan
run with one or more failed checks now reports `image_scan.failed` instead of
`image_scan.completed`, and an image whose last successful check is older than
`maintenance.image_scan.stale_after` (default 72h) reports `image_check.stale` at the end of every
scan run.

`image_scan.failed` must not be suppressible by the same `notify.on_success` policy that silences a
clean scan: a run that failed is not a successful run. It follows `notify.on_failure`, matching
`digest_refresh.failed`.

## Notification Channels

Initial:

- Email.
- Webhook.
- Gotify.
- Apprise-compatible integration.

Future:

- Slack.
- Discord.
- Matrix.
- Telegram.
- ntfy.

All four channels ship as of v0.4c; `configuration.md` shows the configuration keys for email,
webhook, Gotify, and Apprise.

## Notification Philosophy

Do not spam.

Recommended defaults:

- Notify on failures.
- Notify when `digest_refresh.applied` changed something.
- Notify on `release.major_available` if explicitly enabled.
- Do not notify on every no-op check (`digest_refresh.skipped`).
- Batch job summaries: one notification per run, not per service.

## Throttling and Deduplication

To prevent notification storms:

- Deduplicate by `(event_type, resource_id)` within a configurable window (default: 15 minutes).
- Batch `digest_refresh.*` and `prune.*` events into a single run-summary notification per job execution.
- For `agent.offline`: suppress notification until the agent has been offline for at least the configured `flap_suppression_window` (default: 5
  minutes). Do not fire on brief reconnects.

## Notification Routing

Routing and suppression by event class:

```yaml
notifications:
  routes:
    - match:
        event: digest_refresh.failed
      send_to: ["email", "gotify"]
    - match:
        event: release.major_available
      send_to: ["ui-only"]
    - match:
        event: digest_refresh.skipped
      send_to: []   # explicit suppression
```

Routing requirements:

- Match by event name (use canonical names above).
- Match by severity.
- Match by resource type where practical.
- Support explicit suppression.
- Include maintenance run-report links for scheduled job events.

## Security

**Configuration**: notification routing is an admin-only action. See [Security model — Authorization](security.md#authorization).

**Payload content**:

- Must never include secret values, registry credentials, terminal session contents, or raw log data.
- May include resource identifiers (service name, node name), event type, result summary, and a link to the relevant UI detail page.
- Audit webhook tokens used by notification channels must be provided via Docker secrets, not in the config file.

## Related

- [Maintenance run reports](maintenance.md)
- [Security and auditability](security.md)
- [UI structure](ui/README.md)
