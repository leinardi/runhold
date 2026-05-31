# Security

[Feature index](README.md) / Security

## 5. Security Model

### 5.1 Docker Socket Is Highly Privileged

Any component with access to the Docker socket should be treated as highly privileged. In many practical deployments, Docker socket access is
equivalent to host-root-level power.

Security expectations:

- Agents must not expose unauthenticated APIs.
- Agents must not be reachable from untrusted networks.
- Browser clients must not talk directly to agents.
- The controller should mediate all actions.
- Mutating actions must be audited.
- Terminal sessions must be explicitly treated as privileged.

### 5.2 Authentication

Recommended options:

- Reverse proxy authentication.
- OIDC.
- Local admin user as a bootstrap/simple mode.
- API tokens for automation.

OIDC should be supported as the preferred multi-user authentication integration after the bootstrap/simple mode.

Recommended OIDC configuration shape (canonical schema is in
[Configuration and Security — Authentication Config Mechanics](technical-stack/configuration-security.md#authentication-config-mechanics)):

```yaml
auth:
  mode: oidc
  local_admin:
    enabled: true          # fallback only when explicitly configured
    password_file: /run/secrets/driftlock_admin_password
  oidc:
    enabled: true
    issuer: https://auth.example.com/realms/homelab
    client_id: driftlock
    client_secret_file: /run/secrets/driftlock_oidc_client_secret
    role_claim: groups
    admin_groups: ["driftlock-admins"]
    viewer_groups: ["driftlock-viewers"]
```

OIDC requirements:

- Validate issuer, audience, expiry, and signature.
- Support standard authorization code flow.
- Support logout where practical.
- Allow local admin fallback only when explicitly configured.
- Never log tokens, ID token claims containing sensitive data, or client secrets.

### 5.3 Authorization

DriftLock uses a **2-role model: `viewer` and `admin`.**

| Permission                   | viewer | admin |
|------------------------------|--------|-------|
| View inventory               | ✓      | ✓     |
| View logs                    | ✓      | ✓     |
| View audit log               | ✓      | ✓     |
| View maintenance run reports | ✓      | ✓     |
| View metrics                 | ✓      | ✓     |
| Restart containers/services  |        | ✓     |
| Remove containers/services   |        | ✓     |
| Open terminal                |        | ✓     |
| Run digest refresh           |        | ✓     |
| Run prune                    |        | ✓     |
| Trigger maintenance jobs     |        | ✓     |
| Configure notifications      |        | ✓     |
| View settings                |        | ✓     |

OIDC claims or local admin configuration maps users to these roles. API tokens carry a role at issuance.

Sensitive areas that always require `admin`:

- Terminal sessions.
- Remove actions.
- Any operation that mutates runtime state.

### 5.4 Agent Authentication

Controller-agent communication should be authenticated.

Recommended:

- mTLS where practical.
- Agent tokens for simpler setups.
- Optional certificate pinning.
- Explicit agent enrollment.

### 5.5 Network Exposure

DriftLock should be documented as an internal administrative tool.

Default recommendation:

- Do not expose to WAN.
- Place behind an internal reverse proxy.
- Restrict to trusted admin networks or VPN users.
- Keep agents reachable only by the controller or connected outbound to the controller.

### 5.6 Auditability

Every mutating action should create an audit record.

Audit record fields:

- Operation ID.
- Trigger type: manual, schedule, API.
- User or system actor.
- Target type.
- Target identifier.
- Node.
- Previous relevant state.
- Requested action.
- Start time.
- End time.
- Result.
- Error details.

### 5.7 External Audit Sinks

Audit events should be exportable to external systems because Docker socket access is highly privileged.

Recommended sinks:

- Webhook.
- Syslog.

Example:

```yaml
audit:
  sinks:
    - type: webhook
      url: https://example.local/audit
      token_file: /run/secrets/driftlock_audit_webhook_token
    - type: syslog
      address: udp://syslog.local:514
```

Requirements:

- Failed sink delivery must not block the original runtime operation.
- Delivery failures should be visible in health/status pages.
- Secrets and terminal contents must never be exported.
- Exported events should include operation IDs so external logs can be correlated with DriftLock UI history.

## Related

- [Runtime actions](runtime-actions.md)
- [Terminal access](observability/terminal.md)
- [External audit sinks](#57-external-audit-sinks)
