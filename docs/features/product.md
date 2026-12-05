# Product

[Feature index](README.md) / Product

## 1. Product Identity

### 1.1 Name

Runhold

### 1.2 Tagline

> An IaC-safe runtime console for Docker Swarm and Compose.

### 1.3 Longer Description

Runhold is a node-aware Docker runtime console for IaC-managed environments. It provides runtime
truth, container terminals, full logs, safe runtime actions, same-reference image digest refreshes,
scheduled maintenance, pruning, notifications, update forensics, maintenance reporting, and
auditability while deliberately avoiding deployment-authoring features.

### 1.4 Core Promise

Runhold may change runtime state, but it must not change the declared deployment intent.

In practical terms:

- It may restart a service.
- It may remove a service.
- It may refresh a floating image tag to the newest digest behind the same image reference.
- It may show that newer major releases exist.
- It must not change `traefik:3` to `traefik:3.1`.
- It must not change `traefik:3` to `traefik:4`.
- It must not scale services.
- It must not edit service specs, Compose files, environment variables, mounts, labels, networks,
  secrets, or configs.

## Related

- [Guiding principles](principles.md)
- [Supported environments](environments.md)
- [Roadmap](https://github.com/leinardi/runhold/blob/main/docs/features/roadmap.md)
