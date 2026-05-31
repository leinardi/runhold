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

Supported options:

- Reverse proxy auth (user identity via trusted header).
- Local admin user (bootstrap / simple mode).
- OIDC (preferred for multi-user deployments — v0.8+).
- API tokens for automation (carry a role at issuance).

For OSS friendliness, plan for:

```yaml
auth:
  mode: oidc
  oidc:
    issuer: https://auth.example.com
    client_id: driftlock
    client_secret_file: /run/secrets/driftlock_oidc_client_secret
    role_claim: groups      # maps OIDC group claim → viewer or admin
    admin_groups: ["driftlock-admins"]
    viewer_groups: ["driftlock-viewers"]
```

## Authorization

See [Security model](../security.md) for the canonical role definitions. DriftLock uses **2 roles: `viewer` and `admin`**.

Config mechanics for role assignment:

```yaml
auth:
  local_admin:
    enabled: true
    password_file: /run/secrets/driftlock_admin_password

  api_tokens:
    - name: ci-token
      role: admin
      token_file: /run/secrets/driftlock_ci_token
```

Terminal access requires `admin`. Read-only surfaces (dashboard, logs, audit, metrics) require `viewer`.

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
