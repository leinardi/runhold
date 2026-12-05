# Getting Started

This tutorial runs Runhold for the first time: one controller, and one agent on every Docker node.
It covers a Docker Swarm cluster and a single Compose host. For the full deployment shape and every
configuration key, see the [Deployment example](features/deployment-example.md) and
[Configuration](features/configuration.md).

> [!NOTE]
> Runhold has not been released yet. The image names on this page,
> `ghcr.io/leinardi/runhold-controller`, `ghcr.io/leinardi/runhold-agent` and
> `ghcr.io/leinardi/runhold-agent-compose`, are the names the first release will publish. Until
> then, build the images from a checkout of the repository.

## Prerequisites

- Docker Engine on every node you want to observe, and Docker Swarm mode if you run a cluster.
- Root access to each node's Docker socket, `/var/run/docker.sock`. The agent runs as root and is
  highly privileged; read [Security](features/security.md) before you deploy it.
- A network path from each agent to the controller. The agent dials out and listens on no port.
- A long random string to use as the **bootstrap token**, the secret agents enroll with.

## How It Fits Together

The controller serves the web console and the API on port `8080` (`server.addr`, default
`:8080`). Do not expose that port to the internet: put the controller behind an internal reverse
proxy (see [Security § Network Exposure](features/security.md#55-network-exposure)).

Each agent enrolls once: it sends the bootstrap token to `POST /api/agents/enroll` and receives a
persistent agent token. It keeps that token in `agent-state.json` in its `data_dir`
(`/var/lib/runhold/agent` by default), then connects to `/api/agents/connect` with it. Keep
`data_dir` on a volume, so a restarted agent reconnects without enrolling again.

Any key can be set as `RUNHOLD_` plus its path, nested keys joined by `__`: `controller.url` is
`RUNHOLD_CONTROLLER__URL`. An unknown key or `RUNHOLD_*` variable stops startup.

## Configure the Controller

`auth.mode` is required and has no default; the controller refuses to start without it. For a
first deployment, use `local_admin`: HTTP Basic against a bcrypt hash in a file. Write the bcrypt
hash of the admin password, not the password itself, to `/etc/runhold/admin-password`, then the
config to `/etc/runhold/runhold.yaml`. TODO(verify: name a supported tool to generate the bcrypt
hash; the repository ships none.)

```yaml
auth:
  mode: local_admin
  bootstrap_token: "<your bootstrap token>"   # empty closes enrollment
  local_admin:
    password_file: /config/admin-password
```

This file holds the bootstrap token, so keep it private. The controller image runs as UID/GID
`65532`, so both files must be readable by that user. The image stores its database at
`/data/runhold.db` (`RUNHOLD_DB__PATH`) and declares `/data` as a volume: mount a named volume
there. An existing root-owned volume needs a one-time `chown`; see
[Volume ownership](features/deployment-example.md#volume-ownership).

Each agent needs the same token as `controller.bootstrap_token`, in its own config file:

```yaml
controller:
  bootstrap_token: "<your bootstrap token>"
```

## Deploy on Docker Swarm

The stack runs one controller, and an agent on every node as a global service:

```yaml
services:
  runhold-controller:
    image: ghcr.io/leinardi/runhold-controller:latest
    command: ["--config", "/config/runhold.yaml"]
    volumes:
      - runhold-data:/data
      - /etc/runhold/runhold.yaml:/config/runhold.yaml:ro
      - /etc/runhold/admin-password:/config/admin-password:ro
    networks: [runhold]
    deploy:
      placement:
        constraints: [node.role == manager]

  runhold-agent:
    image: ghcr.io/leinardi/runhold-agent:latest
    command: ["--config", "/run/secrets/runhold_agent_config"]
    environment:
      RUNHOLD_CONTROLLER__URL: http://runhold-controller:8080
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - runhold-agent-state:/var/lib/runhold/agent
    secrets: [runhold_agent_config]
    networks: [runhold]
    deploy:
      mode: global

secrets:
  runhold_agent_config:
    external: true

networks:
  runhold:
    driver: overlay

volumes:
  runhold-data:
  runhold-agent-state:
```

Create the agent config as a secret, then deploy the stack:

```bash
docker secret create runhold_agent_config agent.yaml
docker stack deploy -c runhold-stack.yaml runhold
```

At least one agent must run on a manager node, because only agents talk to Docker; the global agent
service satisfies this. The controller's files are bind mounts, so they must exist on the node it
runs on. Route your internal reverse proxy to `runhold-controller:8080`, and list the proxy's
address in `server.trusted_proxies` (see
[Trusted proxies](features/configuration.md#1312-trusted-proxies-servertrusted_proxies)).

## Deploy on a Compose Host

On a single Docker host, run both containers from one Compose file, the controller on loopback:

```yaml
services:
  runhold-controller:
    image: ghcr.io/leinardi/runhold-controller:latest
    command: ["--config", "/config/runhold.yaml"]
    ports: ["127.0.0.1:8080:8080"]
    volumes:
      - runhold-data:/data
      - /etc/runhold/runhold.yaml:/config/runhold.yaml:ro
      - /etc/runhold/admin-password:/config/admin-password:ro

  runhold-agent:
    image: ghcr.io/leinardi/runhold-agent:latest
    command: ["--config", "/etc/runhold/agent.yaml"]
    environment:
      RUNHOLD_CONTROLLER__URL: http://runhold-controller:8080
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - /etc/runhold/agent.yaml:/etc/runhold/agent.yaml:ro
      - runhold-agent-state:/var/lib/runhold/agent

volumes:
  runhold-data:
  runhold-agent-state:
```

```bash
docker compose up -d
curl -fsS http://127.0.0.1:8080/healthz
```

Keep `agent.yaml` readable by root only. On another host, run only the agent service, with
`RUNHOLD_CONTROLLER__URL` pointing at the controller. The URL may use `http://`, `https://`,
`ws://` or `wss://`; for `https://` behind a private CA, set `controller.tls.ca_file`.

To refresh Compose images, use the `runhold-agent-compose` image and list each project under
`compose_projects`; see
[Compose digest refresh](features/deployment-example.md#compose-digest-refresh).

## First Login

Open the console through your reverse proxy, or at <http://127.0.0.1:8080> on the Compose host. The
browser asks for a username and password: enter the admin password. The username is ignored, and
every action is recorded as `admin`.

Each node's agent appears once it has enrolled. A hostname enrolls only once. An agent whose state
volume was lost is refused with `409` until an admin revokes the old agent; see
[Revocation](features/wire-protocol.md#revocation).

## What to Read Next

- [Deployment example](features/deployment-example.md): secrets, TLS and Compose refresh in depth.
- [Configuration](features/configuration.md): every key, and the other auth modes.
- [Security](features/security.md): authentication, agent tokens and network exposure.
- [Runtime actions](features/runtime-actions.md) and [Maintenance](features/maintenance.md).
