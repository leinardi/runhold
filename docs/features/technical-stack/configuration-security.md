# Configuration and Security

[Feature index](../README.md) / [Technical Stack](README.md) / Configuration and Security

This page covers **config mechanics**: where settings live, what YAML keys exist, and how secrets
are wired in. For the security model itself (Docker socket risk, authentication options,
authorization roles, audit), see [Security model](../security.md).

## Configuration Philosophy

Runhold should be IaC-friendly.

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

## Authentication Config Mechanics

This section is the canonical source for `auth` YAML shapes. [Security model —
Authentication](../security.md#52-authentication) and [Configuration](../configuration.md) reference
this page and should match these examples.

`auth.mode` is required and has no default; an empty or unknown mode refuses to start. The
implemented modes are `reverse_proxy`, `local_admin`, `api_tokens` and `none` (authentication
disabled, development only, logged as a warning at startup):

```yaml
auth:
  mode: none   # local development only — every request is an anonymous admin
```

OIDC:

```yaml
auth:
  mode: oidc
  oidc:
    enabled: true
    issuer: https://auth.example.com
    client_id: runhold
    client_secret_file: /run/secrets/runhold_oidc_client_secret
    role_claim: groups      # maps OIDC group claim → viewer or admin
    admin_groups: ["runhold-admins"]
    viewer_groups: ["runhold-viewers"]
```

Local admin bootstrap:

```yaml
auth:
  mode: local_admin
  local_admin:
    enabled: true
    password_file: /run/secrets/runhold_admin_password
```

API tokens for automation (role assigned at issuance). The mode is API-only for the first release:
the console cannot sign in with a bearer token.

```yaml
auth:
  mode: api_tokens
  api_tokens:
    - name: ci-token
      role: admin
      token_file: /run/secrets/runhold_ci_token
```

Reverse proxy is configured via the `auth.mode: reverse_proxy` block and trusted header settings
shown in [`configuration.md`](../configuration.md).

## Authorization

See [Security model — Authorization](../security.md#53-authorization) for the canonical 2-role
definitions (`viewer`, `admin`).

Terminal access requires `admin`. Read-only surfaces (dashboard, logs, audit) require `viewer`.
The Prometheus metrics endpoint is the exception: when enabled it sits outside the role model
entirely and carries no auth check of its own — see
[Security model §5.3](../security.md#53-authorization).

## Secrets Handling

Rules:

- Never display secret values.
- Never store registry credentials in plaintext if avoidable.
- Prefer Docker secrets, mounted files, or environment references.
- Redact sensitive values in logs and audit events.

## Related

- [Security model](../security.md)
- [Configuration](../configuration.md)
- [Labels](../labels.md)
