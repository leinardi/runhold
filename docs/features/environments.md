# Environments

[Feature index](README.md) / Environments

## 3. Supported Environments

### 3.1 Docker Swarm

Swarm should be the primary first-class target.

Required support:

- Swarm nodes.
- Swarm services.
- Swarm tasks.
- Task history.
- Service update status.
- Service rollback status.
- Service image digest status.
- Node-local task containers through agents.
- Swarm networks.
- Swarm configs.
- Swarm secrets metadata.
- Swarm volumes where visible from node-local Docker Engines.

### 3.2 Docker Compose

Compose should be supported as a runtime-observability target.

Required support:

- Detect Compose projects from Docker labels.
- Group containers by Compose project.
- Group containers by Compose service.
- Show Compose-created networks and volumes.
- Show logs and inspect data.
- Allow container-level runtime actions.

Compose digest refresh — both status/visibility and automated refresh — lands in v0.6, gated on DriftLock being able to reliably identify the Compose
project, service, working directory, and configuration files. Until those fields are resolved, digest refresh is skipped and the UI shows the
image status as informational only.

Sequencing:

- Swarm digest refresh: v0.2.
- Compose runtime observability (project/service grouping, logs, terminal): v0.6.
- Compose image status and automated digest refresh: v0.6, gated on project/service identification.

### 3.3 Single-Node Docker

DriftLock should also work for users who run Docker without Swarm.

Supported features:

- Containers.
- Images.
- Networks.
- Volumes.
- Logs.
- Terminal.
- Prune.
- Image digest status.

### 3.4 Non-Goals

- Kubernetes.
- Nomad.
- Podman, at least initially.
- Full CI/CD.
- Image building.
- GitOps orchestration.
- Secret authoring.
- App marketplace/templates.

## Related

- [Architecture](architecture.md)
- [Object model](object-model.md)
- [Compose safety notes](edge-cases.md#158-compose-update-safety)
