# Configuration and Security

[Feature index](../README.md) / [Technical Stack](README.md) / Configuration and Security

## Configuration Philosophy

DriftLock should be IaC-friendly.

Primary configuration should come from:

- YAML config file mounted into the controller.
- Environment variables for secrets and deployment-specific overrides.
- Docker labels for per-resource policy.

The UI should initially be read-only for configuration.

Allowed in UI:

- View active config.
- View schedules.
- View last/next run.
- Trigger predefined jobs.
- Temporarily pause jobs only if explicitly supported.

Avoid initially:

- Creating schedules in UI.
- Editing job policies in UI.
- Editing service definitions.
- Editing Compose files.
- Editing labels/env/mounts/networks.

## Docker Socket Risk

Any component with access to the Docker socket is highly privileged.

Rules:

- Agents should be treated as privileged components.
- Agent API must be authenticated.
- Agent API should not be exposed publicly.
- Controller-agent traffic should use mTLS or another strong authentication mechanism.
- The UI should never talk directly to agents.
- All mutating actions should be audited.

## Authentication

Initial options:

- Reverse proxy auth.
- Local admin user.
- OIDC later.

For OSS friendliness, plan for:

```yaml
auth:
  mode: oidc
  oidc:
    issuer: https://auth.example.com
    client_id: driftlock
```

## Authorization

Use capability-based permissions.

Example roles:

```yaml
roles:
  viewer:
    view: true

  operator:
    view: true
    view_logs: true
    restart: true

  maintainer:
    view: true
    view_logs: true
    restart: true
    run_jobs: true

  admin:
    view: true
    view_logs: true
    restart: true
    remove: true
    terminal: true
    run_jobs: true
```

Terminal access should be separate from log access.

## Secrets Handling

Rules:

- Never display secret values.
- Never store registry credentials in plaintext if avoidable.
- Prefer Docker secrets, mounted files, or environment references.
- Redact sensitive values in logs and audit events.

## Related

- [Configuration](../configuration.md)
- [Security model](../security.md)
- [Labels](../labels.md)
