# Notifications

[Feature index](README.md) / Notifications

## 11. Notifications

### 11.1 Notification Events

Useful notification events:

- Digest refresh available.
- Digest refresh applied.
- Digest refresh failed.
- New major release available.
- New minor/patch release available.
- Scheduled prune failed.
- Scheduled prune reclaimed more than threshold.
- Service update failed.
- Service rolled back.
- Agent offline.
- Node unhealthy.

### 11.2 Notification Channels

Initial recommendations:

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

### 11.3 Notification Philosophy

Do not spam.

Recommended defaults:

- Notify on failures.
- Notify when digest refresh changed something.
- Notify on major release availability if enabled.
- Do not notify on every successful no-op check.
- Batch scheduled job summaries where possible.

### 11.4 Notification Routing

Notifications should support routing and noise control so different event classes can use different channels.

Example:

```yaml
notifications:
  routes:
    - match:
        event: update_failed
      send_to: ["email-admin", "gotify"]
    - match:
        event: new_major_release
      send_to: ["ui-only"]
    - match:
        event: update_success
      send_to: []
```

Routing requirements:

- Match by event type.
- Match by severity.
- Match by resource type where practical.
- Support explicit suppression for noisy success/no-op events.
- Include maintenance report links for scheduled job notifications.

## Related

- [Maintenance run reports](maintenance.md#107-maintenance-run-reports)
- [Security and auditability](security.md)
- [UI structure](ui/)
