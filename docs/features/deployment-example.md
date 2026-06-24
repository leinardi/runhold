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

## Related

- [Architecture](architecture.md)
- [Security model](security.md)
- [Configuration](configuration.md)
