<h1 align="center">
  <img alt="Runhold logo" src="docs/assets/favicon.svg" width="96">
  <br>Runhold
</h1>

<p align="center"><strong>IaC-safe runtime console for Docker Swarm and Docker Compose, for
environments where deployments are managed outside the UI.</strong></p>

<p align="center">
  <a href="https://github.com/leinardi/runhold/actions/workflows/ci.yaml"><img alt="CI"
  src="https://img.shields.io/github/actions/workflow/status/leinardi/runhold/ci.yaml?branch=main&style=flat-square"></a>
  <a href="https://github.com/leinardi/runhold/releases/latest"><img alt="Release"
  src="https://img.shields.io/github/v/release/leinardi/runhold?style=flat-square"></a>
  <a href="https://github.com/leinardi/runhold/actions/workflows/docs.yaml"><img alt="Docs"
  src="https://img.shields.io/github/actions/workflow/status/leinardi/runhold/docs.yaml?branch=main&label=docs&style=flat-square"></a>
  <a href="LICENSE"><img alt="License"
  src="https://img.shields.io/github/license/leinardi/runhold?style=flat-square"></a>
</p>

<p align="center">
  <a href="https://leinardi.github.io/runhold/">Documentation</a> ·
  <a href="#-installation">Install</a> ·
  <a href="CONTRIBUTING.md">Contributing</a>
</p>

Runhold is for operators who deploy through Infrastructure as Code but still need a focused
interface for runtime observability and *safe* intervention: inspecting services and containers
across nodes, restarting or removing runtime resources, refreshing images when a declared
reference resolves to a new digest, viewing logs, and running scheduled maintenance.

Runhold is **deliberately not a deployment platform**. It does not create services, edit Compose
files, or replace IaC workflows. The core invariant: **Runhold may change runtime state, but it
must not change declared deployment intent.**

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/dashboard-dark.png">
    <img alt="The dashboard: the inventory strip, the problems and the recent activity"
    src="docs/assets/screenshots/dashboard-light.png" width="800">
  </picture>
</p>

## ✨ Features

- **Swarm and Compose in one console:** nodes, services, tasks, containers, logs and metrics from
  every Docker host, reported by one agent per node that dials out and listens on no port.
- **Runtime actions, never declared intent:** restart, remove, a terminal and same-reference
  digest refresh. Runhold never edits service specs, Compose files, image tags, environment or
  labels.
- **Scheduled maintenance:** digest refresh, image scans and prune on cron schedules, with a prune
  plan to review first, a protect label, and one lock per job type.
- **Every change audited:** each mutating action records who did what to which target, and the
  outcome; audit events can stream to a webhook or syslog sink.
- **In your language:** the console follows the browser, or the choice in Settings: English, Czech,
  German, Spanish, French, Italian, Dutch, Polish, Brazilian Portuguese, Russian, Swedish, Ukrainian
  or Simplified Chinese. The translations are written and reviewed by machine;
  [corrections are welcome](CONTRIBUTING.md).

## 📦 Installation

On a Docker Swarm cluster, create the agent's config as a secret, then deploy the stack from
[Getting started](docs/getting-started.md#deploy-on-docker-swarm):

```sh
docker secret create runhold_agent_config agent.yaml
docker stack deploy -c runhold-stack.yaml runhold
```

The stack runs one controller, which serves the web console and the API on port `8080`, and an
agent on every node, which reaches the controller over WebSocket and Docker through the local
socket. A single Compose host runs the same two containers from one Compose file; the
`runhold-agent-compose` image adds Compose digest refresh.

> [!NOTE]
> Runhold has not been released yet. The images `ghcr.io/leinardi/runhold-controller`,
> `ghcr.io/leinardi/runhold-agent` and `ghcr.io/leinardi/runhold-agent-compose` are the names the
> first release will publish, for `linux/amd64` and `linux/arm64`. Until then, build them from a
> checkout of the repository.

## 🚀 Usage

Open the console through your internal reverse proxy and sign in. The dashboard lists what needs
attention; Workloads, Containers, Nodes and Resources show the runtime state of every host, and
Maintenance holds the scheduled jobs. Every setting is a key in the YAML config or a `RUNHOLD_`
environment variable ([Configuration](docs/features/configuration.md)).

To try the console without Docker, `make web-demo` serves it with fixture data on
<http://localhost:5173>; [CONTRIBUTING.md](CONTRIBUTING.md#running-locally) runs the full stack
from a checkout.

## 📖 Documentation

The [documentation site](https://leinardi.github.io/runhold/) publishes everything below.

- [Getting started](docs/getting-started.md): deploy the controller and the agents, then sign in.
- [Feature specification](docs/features/README.md): product, architecture, actions, maintenance
  and the API.
- [Deployment example](docs/features/deployment-example.md) and
  [Configuration](docs/features/configuration.md): the full deployment shape and every key.
- [Contributing](CONTRIBUTING.md), the [issue tracker](https://github.com/leinardi/runhold/issues)
  and [how releases are cut](RELEASING.md).

## 🔒 Security

The agent holds the Docker socket, which is close to root on its node. Do not expose Runhold to the
public internet: put the controller behind an internal reverse proxy. Report a vulnerability
privately, as [SECURITY.md](SECURITY.md) describes.

## 📝 License

Licensed under [GPL-3.0-or-later](LICENSE).
