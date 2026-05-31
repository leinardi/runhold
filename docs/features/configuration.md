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
  reverse_proxy:
    trusted_header_user: X-Forwarded-User
  oidc:
    enabled: false
    issuer: https://auth.example.com/realms/homelab
    client_id: driftlock
    client_secret_file: /run/secrets/driftlock_oidc_client_secret

agents:
  mode: direct
  auth: mtls             # alternative: token (simpler, no certs required)

# This is the canonical maintenance config schema. The maintenance.jobs[] array is the
# internal normalized form that DriftLock builds from these keys at startup — do not
# author it directly in config files.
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
    # smtp_host: smtp.example.com
    # smtp_port: 587
    # from: driftlock@example.com
    # to: [admin@example.com]
    # password_file: /run/secrets/driftlock_smtp_password
  webhook:
    enabled: false
    # url: https://example.local/hooks/driftlock
    # token_file: /run/secrets/driftlock_webhook_token
  # gotify:             # planned channel
  #   enabled: false
  # apprise:            # planned channel
  #   enabled: false

terminal:
  enabled: true
  default_shells: ["/bin/bash", "/bin/sh"]
  max_idle: 30m
  max_session_lifetime: 4h
  require_reauth: true
  record_metadata: true
```

### 13.2 Default Ports

| Component  | Port | Protocol | Purpose                                                   |
|------------|------|----------|-----------------------------------------------------------|
| controller | 8080 | HTTP     | Web UI and API (reverse-proxy only; do not expose to WAN) |
| agent      | 8090 | HTTP     | Internal agent API (controller→agent or agent→controller) |

Ports are configurable via the config file (`server.port`, `agent.port`).

### 13.3 Environment Variables

Use env vars for bootstrap and container deployment convenience.

Examples:

```text
DRIFTLOCK_CONFIG=/config/driftlock.yaml
DRIFTLOCK_LOG_LEVEL=info
DRIFTLOCK_DB_PATH=/data/driftlock.db
```

### 13.4 Secrets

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
