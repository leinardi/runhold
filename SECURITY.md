# Security Policy

## Threat model

Driftlock consists of two components with distinct privilege levels:

**Agent** — runs on each Docker node and connects to the host Docker socket (`/var/run/docker.sock`).
Any process with access to the Docker socket should be treated as highly privileged.
In many practical deployments, Docker socket access is equivalent to host-root-level power.
The agent must not expose unauthenticated APIs and must not be reachable from untrusted networks.

**Controller** — mediates all browser/API access to agents. It authenticates users, authorises
actions, dispatches operations to agents, and maintains the audit log. Browser clients must not
talk directly to agents.

Key security expectations:

- Agents must not expose unauthenticated APIs.
- Agents must not be reachable from untrusted networks.
- The controller must mediate all mutating actions.
- Mutating actions must be audited.
- Terminal sessions must be treated as privileged actions.

Do not expose driftlock to the public internet. Place it behind an internal reverse proxy and
restrict access to trusted admin networks or VPN users.

## Supported versions

Only the latest release on the default branch (`main`) receives security fixes.
Older releases are not patched.

## Reporting a vulnerability

**Please do not open a public GitHub issue for security vulnerabilities.**

Use GitHub's private vulnerability reporting:

1. Go to the [Security Advisories](https://github.com/leinardi/driftlock/security/advisories) page.
2. Click **Report a vulnerability**.
3. Fill in the description, affected versions, and reproduction steps.

Expected response time: acknowledgment within 7 days, patch or mitigation plan within 30 days for confirmed issues.
