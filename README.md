# Runhold

> An IaC-safe runtime console for Docker Swarm and Compose.

Runhold is for operators who deploy through Infrastructure as Code but still need a focused
interface for runtime observability and *safe* intervention: inspecting services and containers
across nodes, restarting or removing runtime resources, refreshing images when a declared
reference resolves to a new digest, viewing logs, and running scheduled maintenance.

Runhold is **deliberately not a deployment platform**. It does not create services, edit
Compose files, or replace IaC workflows. The core invariant: **Runhold may change runtime
state, but it must not change declared deployment intent.**

![Runhold dashboard](docs/design_system/screenshots/console/dashboard.png)

## Components

- **controller** — public REST API (`api/openapi.yaml`), auth, cluster inventory, audit log,
  agent hub, embedded Vue 3 web console.
- **agent** — runs on each Docker node against the local Docker Engine socket and dials the
  controller over WebSocket (reverse connectivity; agent-token auth).

## Quickstart (development)

Prerequisites: Go 1.26+, Node.js, Docker, [`pre-commit`](https://pre-commit.com/).

```bash
make frontend-install   # install web dependencies
make run                # build frontend + binaries, start controller + agent
```

Then open <http://localhost:8080>. A frontend-only demo with fixture data:
`make frontend-demo` (<http://localhost:5173>).

`make docker-run` starts the same stack from the container images instead, on
<http://127.0.0.1:8080> only; Ctrl+C removes what it created, and `make docker-run-clean` removes
what a killed run left behind.

## Documentation

- [Documentation index](docs/README.md) — how the doc trees fit together.
- [Feature specification](docs/features/README.md) — product spec and architecture.
- [Implementation status](docs/STATUS.md) — what is built vs. spec'd.
- [Design system](docs/design_system/README.md) — tokens, components, canonical UI kit.
- [Contributing](CONTRIBUTING.md) — build, test, lint, PR conventions.

## License

[GPL-3.0-or-later](LICENSE).
