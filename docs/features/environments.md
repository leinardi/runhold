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

- Detect Compose projects from Docker labels — for **observation**. Labels group and describe what is running; they never authorize a mutation, since
  anything can set one.
- Group containers by Compose project.
- Group containers by Compose service.
- Show Compose-created networks and volumes.
    - As of v0.6 these carry consumer inventory like any other resource: a Compose network a
    running container is attached to, or a volume it mounts, reports **in use** and names the
    container. The honest limit is the stopped case — a network or volume declared only by a
    Compose project whose containers are all stopped has no live attachment and no Swarm
    service reference, so it reads as unused. Phase 6.2's project-level declared-resource
    publisher closes that gap; the projection already accepts declared references from a
    second source, so it lands as an addition rather than a rework.
- Show logs and inspect data.
- Allow container-level runtime actions.

Compose digest refresh — both status/visibility and automated refresh — lands in v0.6, behind one gate:

> **Explicit per-project operator configuration is the authoritative gate for Compose digest refresh.** A `compose_projects` entry in the agent's own
> configuration — naming the project, its absolute working directory, and its config and env files — is what makes a project refreshable. Labels
> corroborate identity during preflight and are never sufficient alone. Without a matching entry, Compose image status is informational-only and
> refresh is unavailable.

The reason is not that the information is unavailable elsewhere. Compose stamps `com.docker.compose.project.working_dir` and
`.config_files` on the containers it creates, and `docker compose ls` reports the same. The reason is that those are **self-asserted values from an
untrusted source**: every Compose label is an ordinary label that anything can set with `docker run --label`, so a refresh driven by them would let a
container nominate its own project, its own directory, and its own files for a mutation Runhold performs with the Docker socket.

The operator's entry is the only *authenticated* statement of those facts, and it does more than assert them: it is what grants the agent permission
to read those paths at all, and it carries what no label records — the env files a project loads and the profiles it runs under, both of which change
what Compose considers part of the project.

Preflight still checks the labels, in the other direction: the container's `com.docker.compose.project` and `com.docker.compose.service` must match the
configured entry, and a mismatch refuses. Corroboration narrows what a configured entry may act on; it never widens it.

An unconfigured project stays fully observable — grouping, logs, terminal, image status — with refresh visibly unavailable and the reason given, rather
than silently missing.

Sequencing:

- Swarm digest refresh: v0.2.
- Compose runtime observability (project/service grouping, logs, terminal): v0.6.
- Compose image status and automated digest refresh: v0.6, gated on an explicit `compose_projects` entry per project.

### 3.3 Single-Node Docker

Runhold should also work for users who run Docker without Swarm.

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
