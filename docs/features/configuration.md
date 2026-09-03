# Configuration

[Feature index](README.md) / Configuration

## 13. Configuration

### 13.1 Config File First

Runhold should be configurable via a mounted file so IaC remains authoritative.

Example:

```yaml
server:
  public_url: "https://runhold.example.internal"
  timezone: Europe/Berlin

auth:
  mode: reverse_proxy
  reverse_proxy:
    trusted_header_user: X-Forwarded-User
  oidc:
    enabled: false
    issuer: https://auth.example.com/realms/homelab
    client_id: runhold
    client_secret_file: /run/secrets/runhold_oidc_client_secret

agents:
  mode: direct
  auth: mtls             # alternative: token (simpler, no certs required)

# This is the canonical maintenance config schema. The maintenance.jobs[] array is the
# internal normalized form that Runhold builds from these keys at startup — do not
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

# Retention windows for controller-side history tables, each with its own background prune
# sweep. events covers persisted Docker daemon events (the timeline's docker lane);
# service_update_history covers persisted Swarm rollout-state transitions (the timeline's swarm
# lane only — the forensics panel renders from the current ServiceForensics shape, not this
# history table); tasks covers terminal (complete/failed/shutdown/rejected/orphaned) task rows.
# All three reject a non-positive retention as invalid config rather than treating it as "keep
# forever".
events:
  retention: 168h
  prune_interval: 1h

tasks:
  retention: 168h
  prune_interval: 1h

service_update_history:
  retention: 168h
  prune_interval: 1h

notifications:
  routes: []
  channels:
    email:
      enabled: false
      # smtp_host: smtp.example.com
      # smtp_port: 587
      # from: runhold@example.com
      # to: [admin@example.com]
      # password_file: /run/secrets/runhold_smtp_password
    webhook:
      enabled: false
      # url: https://example.local/hooks/runhold
      # token_file: /run/secrets/runhold_webhook_token
    gotify:
      enabled: false
      # url: https://gotify.example.local
      # token_file: /run/secrets/runhold_gotify_token
    apprise:
      enabled: false
      # url: https://apprise.example.local

terminal:
  enabled: true
  default_shells: ["/bin/bash", "/bin/sh"]
  max_idle: 30m
  max_session_lifetime: 4h
  require_reauth: true
  record_metadata: true
```

v0.3 enforces `terminal.enabled`, `terminal.default_shells`, and `terminal.max_session_lifetime`.
`max_idle`, `require_reauth`, and `record_metadata` are accepted and validated but not yet
enforced — idle timeout, re-authentication, and session metadata recording are deferred to v0.8
(see [Terminal — current v0.3 implementation](observability/terminal.md#current-v03-implementation)).

### 13.2 Default Ports

| Component | Port | Protocol | Purpose |
| --- | --- | --- | --- |
| controller | 8080 | HTTP | Web UI and API (reverse-proxy only; do not expose to WAN) |
| agent | 8090 | HTTP | Internal agent API (controller→agent or agent→controller) |

Ports are configurable via the config file (`server.port`, `agent.port`).

### 13.3 Environment Variables

Use env vars for bootstrap and container deployment convenience.

Examples:

```text
RUNHOLD_CONFIG=/config/runhold.yaml
RUNHOLD_LOG_LEVEL=info
RUNHOLD_DB_PATH=/data/runhold.db
```

### 13.4 Registry Credentials (v0.2+)

Runhold resolves remote image digests via the controller. Private registries require
credentials; plaintext `password:` keys are rejected at startup. Two auth types are supported.
Cross-reference `docs/features/images.md` §Images 4.

**type: file** — read credentials from mounted secret files (recommended for Docker Swarm):

```yaml
registries:
  - host: ghcr.io
    auth:
      type: file
      username_file: /run/secrets/ghcr_username
      password_file: /run/secrets/ghcr_token
  - host: registry.example.com
    auth:
      type: file
      username_file: /run/secrets/reg_user
      password_file: /run/secrets/reg_pass
```

**type: env** — read credentials from environment variables (useful in dev / CI):

```yaml
registries:
  - host: ghcr.io
    auth:
      type: env
      username_env: GHCR_USERNAME   # name of the env var, not the value
      password_env: GHCR_TOKEN
```

Credential values are never logged, stored in audit events, or exposed via the API.

Environment override (koanf indexed paths): `RUNHOLD_REGISTRIES__0__HOST`, `RUNHOLD_REGISTRIES__0__AUTH__PASSWORD_FILE`, etc.

### 13.5 Image Update Policy (v0.2+)

`image.update_policy` sets the controller-wide default update behaviour for resources that have
no explicit `runhold.update` label. If a label is present it always wins.

```yaml
image:
  update_policy: ""   # unspecified (SourceDefault) — equivalent to "digest-refresh"
```

| Value | Behaviour |
| --- | --- |
| `""` / omitted | Unspecified; treated as `digest-refresh` |
| `"digest-refresh"` | Auto-refresh eligible when a new digest is available |
| `"monitor-only"` | Show update state but never auto-refresh |
| `"disabled"` | Skip update checks entirely |

Environment variable override: `RUNHOLD_IMAGE__UPDATE_POLICY`.

Example — opt all services into monitor-only by default, with individual services opting in via label:

```yaml
image:
  update_policy: monitor-only
```

Service-level override (beats the config default):

```
runhold.update=digest-refresh
```

### 13.5.1 Release Detection (v0.7+)

Release detection reports that a newer version of an image exists. It is informational only:
Runhold never changes a tag, and no release candidate can become a refresh target.

```yaml
image:
  release_check: ""               # unspecified (SourceDefault) — equivalent to "semver"
  release_check_interval: 6h      # tag-list TTL; minimum 15m
  release_tag_hard_limit: 50000   # minimum 1000
```

| Key | Default | Values |
| --- | --- | --- |
| `image.release_check` | `""` | `semver` discovers newer releases from the repository's tags; `off` skips detection; `""` / omitted is unspecified and behaves as `semver`. Digest checks are unaffected either way. Writing `semver` explicitly is not the same statement as leaving it unset: both run the same detection, but only the first makes a target's `policySource` report `config`. |
| `image.release_check_interval` | `6h` | At least `15m`. How long a repository's tag list is reused before it is fetched again — deliberately separate from the 5-minute digest cache, since a tag list is far more expensive to fetch and nothing acts on it. |
| `image.release_tag_hard_limit` | `50000` | At least `1000`. Beyond it a repository is recorded as `check-failed` ("tag list exceeds N entries"). Enforced **during** pagination: listing stops as soon as the count is exceeded, so such a repository is never silently truncated and never fully downloaded. |

Per-resource `runhold.release-check` labels always win over the config default; the resolved
precedence — label > config > built-in default — is reported as the `policySource` of the release
status. An unrecognized label value is logged once and treated as `semver`, because a typo means
the operator asked for detection and misspelled how, and answering with silence would look exactly
like a repository that has no newer releases.

A resource with `runhold.update: disabled` reports its release status as `disabled` as well
(`labels.md`: "ignore for update and image checks"). `monitor-only` is checked normally — it asks
for status without action, which is all release detection ever produces.

Environment variable overrides: `RUNHOLD_IMAGE__RELEASE_CHECK`,
`RUNHOLD_IMAGE__RELEASE_CHECK_INTERVAL`, `RUNHOLD_IMAGE__RELEASE_TAG_HARD_LIMIT` — the double
underscore separates config sections, so a single one would name a top-level key that does not
exist and would be dropped without a diagnostic.

### 13.6 Secrets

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
