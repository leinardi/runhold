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

Maintenance jobs emit events referencing these names. See [Maintenance](maintenance.md) for per-job
notification config.

All 15 names above are registered (valid in `notifications.routes[].match.event`), and as of v0.7
every one of them has a runtime emitter: `digest_refresh.*`, `image_scan.*`, `image_check.stale`,
`prune.*`, `agent.offline`, `node.unhealthy`, `service.update_failed`, `service.rolled_back`
(v0.5), and `release.*` (v0.7, published at the end of every scan run by release detection).
`image_scan.failed` and `image_check.stale` landed in v0.6 Phase 1, closing the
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

> **Rust implementation (from the cutover):** the email channel requires TLS. A server that does
> not offer STARTTLS is refused after its greeting, before any password, address or message is
> sent, unless `notifications.channels.email.allow_plaintext: true` opts in, for a relay on a
> trusted network; even then the password goes in plain text only to a localhost name, as in Go.
> Go sent in plain text to any server without STARTTLS (difference 35 in the
> [port record](../rust-port.md#intended-differences-from-go), maintainer-approved 2026-11-24).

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
- Batch `digest_refresh.*` and `prune.*` events into a single run-summary notification per job
  execution.
- For `agent.offline`: suppress notification until the agent has been offline for at least the
  configured `flap_suppression_window` (default: 5 minutes). Do not fire on brief reconnects.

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

### Release notifications (v0.7)

The two `release.*` events are delivered **only to a route that names them**. A route matching on
severity or resource type alone — or a catch-all — never catches one.

They are the only events with that rule, because they are the only ones that are not about this
deployment: an upstream project cut a release, Runhold will not adopt it, and it will keep being
true until someone changes their IaC. An operator who routes every `info` notification is asking
about their own cluster, and enrolling every upstream release of every image they run would make
that route unusable. Turning them on is the one line above that says so.

`ui-only` is a real delivery for a release, not the documented no-op it is elsewhere: nothing else
on the browser event stream says a newer version exists, so the controller publishes a
`notification.ui` event and the console shows a toast.

**Delivery gates the "already told you" record.** Detection stores what it found; a separate
watermark stores what was delivered, and only a notification that reached **every** channel its
route named advances it:

- No route matches → nothing delivered, nothing recorded. The release is re-evaluated on the next
  scan and dropped at routing, which costs nothing.
- Any channel fails — a send error, a channel the config never built (disabled or misspelled), or a
  `ui-only` publish the bus would not accept — → nothing recorded. The whole route is retried on the
  next scan, so channels that already succeeded see a duplicate. That is the accepted trade:
  per-channel watermarks are the follow-up if it proves noisy.
- Enabling a channel later therefore delivers the release that is currently visible, once.

The 15-minute dedup window still applies on top, for burst suppression within a run.

## Security

**Configuration**: notification routing is an admin-only action. See [Security model —
Authorization](security.md#53-authorization).

**Payload content**:

- Must never include secret values, registry credentials, terminal session contents, or raw log
  data.
- May include resource identifiers (service name, node name), event type, result summary, and a link
  to the relevant UI detail page.
- Audit webhook tokens used by notification channels must be provided via Docker secrets, not in the
  config file.

> **Rust implementation (from the cutover):** a channel's failure reaches only the notifier's warn
> log, and every URL in it names only the scheme and `host[:port]`: the webhook, Gotify and
> Apprise channels write `https://hooks.slack.com/…` for a URL with anything after the host, the
> `/…` marking a dropped path, query, fragment or userinfo, and a bare origin as it is. Go's texts
> held the whole URL (difference 36, maintainer-approved 2026-11-24). After Go's prefixes, a
> connection, TLS or secret-file failure carries the Rust HTTP client's, SMTP client's or
> operating system's wording (difference 25).

## Related

- [Maintenance run reports](maintenance.md)
- [Security and auditability](security.md)
- [UI structure](ui/README.md)
