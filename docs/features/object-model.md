# Object Model

[Feature index](README.md) / Object Model

## 6. Core Object Model

### 6.1 Swarm Objects

Required:

- Node.
- Service.
- Task.
- Container.
- Network.
- Volume.
- Config.
- Secret metadata.

### 6.2 Compose Objects

Required:

- Project.
- Service.
- Container.
- Network.
- Volume.

Compose grouping should use standard Compose labels where available.

### 6.3 Image Objects

Required:

- Declared/effective image reference.
- Registry.
- Repository.
- Tag.
- Digest.
- Local image ID.
- Repo digests.
- Platform / architecture.
- Remote digest for same reference.
- Available semver-like tags.
- Release status.

### 6.4 Operation Objects

Operations should be unified across manual and scheduled actions.

Example operation types:

- `container_restart`.
- `container_stop`.
- `container_remove`.
- `service_restart`.
- `service_remove`.
- `image_digest_refresh`.
- `node_prune`.
- `terminal_session`.

Each operation should have:

- Trigger: manual, schedule, API.
- Actor: user, scheduler, token.
- Target.
- Result.
- Logs.
- Timing.

## Related

- [Observability](observability/)
- [Runtime actions](runtime-actions.md)
- [Image intelligence](images.md)
