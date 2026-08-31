# Deployment Example

[Feature index](README.md) / Deployment Example

## Example Swarm Deployment Shape

This is an illustrative deployment shape for Docker Swarm. Secrets and TLS certificates must be provisioned by IaC; this example shows the expected
mounts and variables.

There are two connectivity modes. Choose **one** and use the matching example.

---

### Direct Mode

The controller dials each agent over the overlay network. Agents must be reachable from the controller.

```yaml
services:
  runhold-controller:
    image: ghcr.io/example/runhold-controller:latest
    environment:
      RUNHOLD_CONFIG: /config/runhold.yaml
      RUNHOLD_DB_PATH: /data/runhold.db
      RUNHOLD_LOG_LEVEL: info
    volumes:
      - runhold-data:/data
      - ./runhold.yaml:/config/runhold.yaml:ro
      # mTLS: mount controller cert + CA (or omit if using agent tokens)
      # - /run/secrets/runhold_controller_cert:/certs/controller.crt:ro
      # - /run/secrets/runhold_controller_key:/certs/controller.key:ro
      # - /run/secrets/runhold_ca:/certs/ca.crt:ro
    secrets:
      - runhold_oidc_client_secret     # optional: required if auth.oidc.enabled
      - runhold_audit_webhook_token    # optional: required if audit webhook is set
    networks:
      - runhold
    deploy:
      placement:
        constraints:
          - node.role == manager
    # Controller is NOT exposed publicly. Place it behind an internal reverse proxy.
    # The reverse proxy forwards X-Forwarded-User and handles TLS termination.

  runhold-agent:
    image: ghcr.io/example/runhold-agent:latest
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      # mTLS: mount agent cert + CA (or omit if using agent tokens)
      # - /run/secrets/runhold_agent_cert:/certs/agent.crt:ro
      # - /run/secrets/runhold_agent_key:/certs/agent.key:ro
      # - /run/secrets/runhold_ca:/certs/ca.crt:ro
    secrets:
      - runhold_agent_token            # alternative to mTLS; set one or the other
    networks:
      - runhold
    deploy:
      mode: global

secrets:
  runhold_oidc_client_secret:
    external: true
  runhold_audit_webhook_token:
    external: true
  runhold_agent_token:
    external: true

networks:
  runhold:
    driver: overlay
    attachable: false

volumes:
  runhold-data:
```

---

### Reverse Mode

Agents dial out to the controller and maintain a persistent connection. Use this when inbound connections from the controller to agents are
impractical (firewall-restricted nodes, remote sites).

```yaml
services:
  runhold-controller:
    image: ghcr.io/example/runhold-controller:latest
    environment:
      RUNHOLD_CONFIG: /config/runhold.yaml
      RUNHOLD_DB_PATH: /data/runhold.db
      RUNHOLD_LOG_LEVEL: info
    volumes:
      - runhold-data:/data
      - ./runhold.yaml:/config/runhold.yaml:ro
      # mTLS: mount controller cert + CA (or omit if using agent tokens)
      # - /run/secrets/runhold_controller_cert:/certs/controller.crt:ro
      # - /run/secrets/runhold_controller_key:/certs/controller.key:ro
      # - /run/secrets/runhold_ca:/certs/ca.crt:ro
    secrets:
      - runhold_oidc_client_secret     # optional: required if auth.oidc.enabled
      - runhold_audit_webhook_token    # optional: required if audit webhook is set
    networks:
      - runhold
    deploy:
      placement:
        constraints:
          - node.role == manager
    # Controller is NOT exposed publicly. Place it behind an internal reverse proxy.
    # The reverse proxy forwards X-Forwarded-User and handles TLS termination.

  runhold-agent:
    image: ghcr.io/example/runhold-agent:latest
    environment:
      RUNHOLD_CONTROLLER_URL: http://runhold-controller:8080  # or https + mTLS
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      # mTLS: mount agent cert + CA (or omit if using agent tokens)
      # - /run/secrets/runhold_agent_cert:/certs/agent.crt:ro
      # - /run/secrets/runhold_agent_key:/certs/agent.key:ro
      # - /run/secrets/runhold_ca:/certs/ca.crt:ro
    secrets:
      - runhold_agent_token            # alternative to mTLS; set one or the other
    networks:
      - runhold
    deploy:
      mode: global
    # In reverse mode the agent does not listen on an inbound port.
    # Remove the agent port from any firewall allowlists.

secrets:
  runhold_oidc_client_secret:
    external: true
  runhold_audit_webhook_token:
    external: true
  runhold_agent_token:
    external: true

networks:
  runhold:
    driver: overlay
    attachable: false

volumes:
  runhold-data:
```

---

### Compose Digest Refresh

Same-reference digest refresh for Compose workloads runs **on the agent**, by invoking Compose against the operator's own project files. It is opt-in
per project and needs three things the examples above do not provide: an agent image that ships the Docker CLI and the Compose plugin, an agent
config listing the projects, and mounts that let the agent and the Docker daemon resolve those files to the *same* files.

The default `runhold-agent` image ships neither tool on purpose — an operator who has not opted into Compose refresh gets no new binaries in their
runtime. That agent stays fully operational in every other respect and reports Compose refresh as unavailable, giving the missing CLI as the reason.
Use `runhold-agent-compose` where refresh is wanted.

```yaml
services:
  runhold-agent:
    image: ghcr.io/example/runhold-agent-compose:latest
    command: ["--config", "/etc/runhold/agent.yaml"]
    environment:
      RUNHOLD_CONTROLLER_URL: http://runhold-controller:8080
      # Explicit, not inherited: the runtime image is distroless and may define no $HOME, which is
      # where the Docker CLI would otherwise look for its config.
      DOCKER_CONFIG: /etc/runhold/docker-config
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - /etc/runhold/agent.yaml:/etc/runhold/agent.yaml:ro
      # The project, at the same path on both sides. See "Host and container paths must match".
      - /srv/compose/media:/srv/compose/media:ro
      # Registry credentials, needed only for images that cannot be resolved anonymously.
      - /etc/runhold/docker-config:/etc/runhold/docker-config:ro
    secrets:
      - runhold_agent_token
    networks:
      - runhold
    deploy:
      mode: global
```

The agent config names the projects this agent may refresh:

```yaml
# /etc/runhold/agent.yaml
compose_projects:
  media:                                  # operator-chosen key; only the fields below are read
    project_name: media                   # must equal the project's com.docker.compose.project label
    working_dir: /srv/compose/media       # absolute
    config_files:                         # relative to working_dir, in Compose's own order
      - compose.yaml
      - compose.prod.yaml
    env_files:                            # optional; contents are never read by Runhold
      - .env
    profiles: []                          # optional; must match how the project is normally started
```

An entry here is the **authority** on whether a project may be refreshed. Container labels corroborate identity during preflight but never establish
it: anything can set a label, so a Compose workload with no entry is observed and never refreshed.

#### Host and container paths must match

Compose resolves bind sources itself and hands the resulting paths to the daemon, which resolves them on the **host**. A containerized agent resolves
the same paths inside its own mount namespace. So a relocating mount — `/srv/compose/media` on the host mounted at `/app/media` in the agent — leaves
both sides saying the same path and meaning different files.

The agent refuses rather than assuming: for every path a project depends on, it requires a bind mount whose source and destination are identical and
which contains that path, and it reports the project ineligible with that reason otherwise. `working_dir` being covered is not enough — an env file
that resolves outside it needs its own identical-path mount.

This applies to the project's files only. `DOCKER_CONFIG` is read by the agent and by the process it starts, both inside the same namespace, so it
needs no matching host path.

Read-only mounts are correct: Runhold never writes to a project's files. Refresh runs `up` for one service with `--pull always` and a pinned argv, and
never edits a Compose file, an image tag, or an environment value.

#### Registry credentials

An image the controller already resolved anonymously needs no credential on the agent. Anything else needs an **inline** entry for that registry in
the agent's Docker config, and a missing one disables refresh for that workload — naming the registry — rather than for the project.

The mounted `config.json` is validated before Compose is allowed to see it, and only a top-level `auths` map with inline-auth fields is accepted. Any
other key — `credsStore`, `credHelpers`, `cliPluginsExtraDirs`, `proxies`, or anything this build does not recognize — makes **every** project on that
agent unrefreshable, with the offending key named in the reason. Two consequences worth planning for:

- **Credential helpers are not supported.** They are external executables, and the image has no shell and no package manager. A registry that needs
  one is reported as having no credential rather than being silently invoked.
- **Do not mount a developer's `~/.docker/config.json`.** A CLI that has ever run `docker login` on a desktop writes `credsStore`, which is refused.
  Provision a dedicated file containing only `auths`, from IaC, the way any other credential is provisioned.

Credentials are never logged, never persisted, and never copied to a second file — the mounted directory is used where it is. The agent advertises
only the set of registry hosts it holds a credential for; no usernames and no secret material cross the wire.

#### Config changes require a restart

`compose_projects` is read once, at startup. Editing it has no effect until the agent process restarts, and the agent honestly reports on the
configuration it is actually running with rather than on a file it has not read. What *is* re-evaluated on every heartbeat is runtime capability
against that configuration: whether the CLI is still there, whether the files are still readable, whether the mounts still prove path identity.

#### Native (non-containerized) agents

An agent running as a host binary has nothing to prove about paths: it and the daemon share one filesystem view, so the path-identity check passes
trivially and no mounts are involved. Two things still apply:

- Compose must be installed somewhere the agent resolves **itself**: the pinned plugin path the container image uses
  (`/usr/local/lib/docker/cli-plugins/docker-compose`), one of the standard system plugin directories, or `docker-compose` on `PATH`. It is never
  resolved through `docker compose`, because plugin resolution consults `$DOCKER_CONFIG/cli-plugins` and honors `cliPluginsExtraDirs` from the config
  file there — which would let that file choose the binary this agent runs as root with the Docker socket. A user-local install under
  `~/.docker/cli-plugins` is in that same operator-config territory and is not searched: install it system-wide.
- `DOCKER_CONFIG` should still be set explicitly in the service unit, for the same reason as above and so the agent and the operator agree on which
  credentials are in play.

---

## Default Ports

| Service | Port | Purpose |
| --- | --- | --- |
| controller | 8080 | HTTP (reverse-proxy only; do not expose to WAN) |
| agent | 8090 | Internal agent API (direct mode only) |

In reverse mode the agent dials out to the controller and does not listen on port 8090.

## Heads-up

- The agent has Docker socket access and is highly privileged.
- The controller port must not be exposed to the WAN. Use an internal reverse proxy.
- Use either mTLS (uncomment the cert mounts) or agent tokens — not both. See [Security model](security.md#agent-authentication).
- `RUNHOLD_DB_PATH` must match the volume mount path; default is `/data/runhold.db`.
- Secrets blocks are shown as `external: true` — create them with `docker secret create` from IaC.
- The controller must run on a Swarm manager node for cluster-level operations (service updates, `node ls`). The `deploy.placement.constraints` shown
  above enforces this. See [Swarm operation dispatch](architecture.md#48-swarm-operation-dispatch).
- Compose refresh needs the `runhold-agent-compose` image, project mounts at identical host and container paths, and an agent restart after any
  `compose_projects` change. See [Compose digest refresh](#compose-digest-refresh).

## Related

- [Architecture](architecture.md)
- [Security model](security.md)
- [Configuration](configuration.md)
