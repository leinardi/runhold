# Configuration

[Feature index](README.md) / Configuration

## 13. Configuration

### 13.1 Config File First

DriftLock should be configurable via a mounted file so IaC remains authoritative.

Example:

```yaml
server:
  public_url: "https://driftlock.example.internal"
  timezone: Europe/Berlin

auth:
  mode: reverse_proxy
  trusted_header_user: X-Forwarded-User
  oidc:
    enabled: false
    issuer: https://auth.example.com/realms/homelab
    client_id: driftlock
    client_secret_file: /run/secrets/driftlock_oidc_client_secret

agents:
  mode: direct
  auth: mtls

maintenance:
  digest_refresh:
    enabled: true
    schedule: "0 4 * * *"
  prune:
    enabled: true
    schedule: "30 4 * * 0"
    policy:
      until: 168h
      volumes: false
      all_images: false

metrics:
  prometheus:
    enabled: true
    path: /metrics

audit:
  sinks: []

notifications:
  routes: []
  email:
    enabled: false
  webhook:
    enabled: false

terminal:
  enabled: true
  default_shells: ["/bin/bash", "/bin/sh"]
  max_idle: 30m
  max_session_lifetime: 4h
  require_reauth: true
  record_metadata: true
```

### 13.2 Environment Variables

Use env vars for bootstrap and container deployment convenience.

Examples:

```text
DRIFTLOCK_CONFIG=/config/driftlock.yaml
DRIFTLOCK_LOG_LEVEL=info
DRIFTLOCK_DB_PATH=/data/driftlock.db
```

### 13.3 Secrets

Use Docker secrets or mounted secret files for:

- Registry credentials.
- OIDC client secrets.
- SMTP passwords.
- Webhook tokens.
- Agent tokens.

## Related

- [Security model](security.md)
- [Maintenance](maintenance.md)
- [Notifications](notifications.md)
