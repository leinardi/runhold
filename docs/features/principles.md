# Principles

[Feature index](README.md) / Principles

## 2. Guiding Principles

### 2.1 IaC Is the Source of Truth

DriftLock assumes services and containers are deployed by external IaC. The UI must not become a second source of truth.

The tool should therefore avoid any feature that would cause long-term divergence between the running Docker state and the declarative deployment
source.

### 2.2 Runtime Interventions Are Allowed

Runtime interventions are allowed when they are operational in nature and do not redefine the application configuration.

Examples:

- Restarting a container.
- Restarting a Swarm service by recreating its tasks.
- Removing a failed/stopped container.
- Removing a service entirely, knowing IaC can recreate it later.
- Removing unused resources.
- Refreshing the digest behind the same image reference.

### 2.3 Same-Reference Image Refresh Only

Image updates are allowed only when the declared image reference remains unchanged.

Examples:

| Declared image reference      | Allowed automated action                                 | Forbidden automated action     |
|-------------------------------|----------------------------------------------------------|--------------------------------|
| `openspeedtest/latest:latest` | Refresh to newer digest behind `latest`                  | Change to another tag          |
| `dhi.io/traefik:3`            | Refresh to newer digest behind `3`                       | Change to `3.1`, `3.2`, or `4` |
| `myapp:v1.2.3`                | Refresh only if `v1.2.3` itself points to a newer digest | Change to `v1.2.4` or `v2.0.0` |
| `myapp:v1.2.3@sha256:abc...`  | Monitor only                                             | Replace digest automatically   |
| `myapp@sha256:abc...`         | Monitor only                                             | Replace digest automatically   |

### 2.4 New Release Detection Is Informational Only

DriftLock may show that newer minor, patch, or major releases exist. This is a visual or notification feature only.

It must not automatically upgrade to a different tag.

For example, if the running service uses:

```text
myapp:v1.2.3
```

DriftLock may show:

```text
v1.2.4 available
v1.3.0 available
v2.0.0 available
```

But it must not perform those upgrades.

### 2.5 Safe by Default

Dangerous operations must be explicit, visible, audited, and preferably disabled unless configured.

Examples:

- Volume pruning should be disabled by default.
- Digest-pinned images should be monitor-only by default.
- Unknown image policies should default to monitor-only or require explicit opt-in.
- Mutating actions should be logged.
- Terminal sessions should be treated as privileged actions.

### 2.6 No Deployment Authoring

DriftLock must not become a Portainer-like or Komodo-like deployment platform.

Forbidden by design:

- Create Swarm services.
- Create Compose stacks.
- Edit Compose YAML.
- Edit Swarm service specs.
- Change replicas.
- Change image tags.
- Change environment variables.
- Change labels.
- Change mounts.
- Change networks.
- Attach or detach secrets/configs.
- Create secrets/configs from the UI.
- Build images.
- Provide app templates.
- Manage Git deployment workflows as a first-class feature.

## Related

- [Runtime actions](runtime-actions.md)
- [Image intelligence](images.md)
- [Labels](labels.md)
