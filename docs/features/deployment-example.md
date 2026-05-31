# Deployment Example

[Feature index](README.md) / Deployment Example

## 18. Example Swarm Deployment Shape

```yaml
services:
  driftlock-controller:
    image: ghcr.io/example/driftlock-controller:latest
    volumes:
      - driftlock-data:/data
      - ./driftlock.yaml:/config/driftlock.yaml:ro
    networks:
      - driftlock

  driftlock-agent:
    image: ghcr.io/example/driftlock-agent:latest
    mode: global
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    networks:
      - driftlock

networks:
  driftlock:
    driver: overlay
    attachable: false

volumes:
  driftlock-data:
```

Heads-up:

- The agent has Docker socket access and is highly privileged.
- Controller and agent traffic should be authenticated.
- This example is illustrative, not a final secure production config.

## Related

- [Architecture](architecture.md)
- [Security model](security.md)
- [Configuration](configuration.md)
