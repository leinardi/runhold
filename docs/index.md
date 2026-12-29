---
title: Home
template: home.html
hide: [navigation, toc]
home:
  text: Act on what's running. Your code stays in charge.
  tagline: IaC-safe runtime console for Docker Swarm and Docker Compose, for environments where deployments are managed outside the UI.
  logo: assets/favicon.svg
  actions:
    - { text: Get started, link: getting-started/, primary: true }
    - { text: GitHub, link: https://github.com/leinardi/runhold }
---

<div class="rdt-showcase" markdown>

![The dashboard: inventory counts above a list of
problems](assets/screenshots/dashboard-light.png){ .only-light }
![The dashboard, dark style: inventory counts above a list of
problems](assets/screenshots/dashboard-dark.png){ .only-dark }

Missing replicas, failed tasks, rollbacks and offline agents from every node, in one list.

</div>

## New images, without touching your files

Pick up a rebuilt image by hand or on a schedule. Runhold follows the tag you declared and never
changes it.

![An image update card: the declared tag, the running digest, a newer digest in the registry and the
Refresh digest button](assets/screenshots/refresh-light.png){ .only-light }
![An image update card, dark style: the declared tag, the running digest, a newer digest in the
registry and the Refresh digest button](assets/screenshots/refresh-dark.png){ .only-dark }

| You declare | Runhold |
| --- | --- |
| `traefik:3` | Refreshes to the newest image behind `3`, and never moves you to `4` |
| `postgres:16.2` | Treats the version as pinned, and shows you when a newer one is out |
| `myapp@sha256:abc...` | Never replaces the digest |

There is no button to scale a service or to edit a Compose file, a label or an environment variable.
Those changes belong in your code.

## See what needs you, across every node

Swarm services and Compose projects share one console. Read the logs, open a terminal, restart or
remove what is stuck, and find every change in the audit log.

<div class="rdt-gallery" markdown>

![Nodes: a card for each node with its status, disk use and
containers](assets/screenshots/nodes-light.png){ .only-light }
![Nodes, dark style: a card for each node with its status, disk use and
containers](assets/screenshots/nodes-dark.png){ .only-dark }
Status, disk use and the space a prune would free, node by node.

![Maintenance: scheduled jobs and their recent
runs](assets/screenshots/maintenance-light.png){ .only-light }
![Maintenance, dark style: scheduled jobs and their recent
runs](assets/screenshots/maintenance-dark.png){ .only-dark }
Refresh, scan and prune on your schedule. Try a refresh or a prune as a dry run first.

</div>

## Deploy it like everything else you run

One stack file starts the controller and an agent on every Swarm node. The agents connect out and
listen on no port.

- The agent needs root access to each node's Docker socket. The
  [security model](features/security.md) explains what that means.
- Keep the controller on your internal network, behind a reverse proxy.
- Compose image refresh is opt-in: you list
  [each project](features/deployment-example.md#compose-digest-refresh) that Runhold may refresh.

<div class="rdt-install" markdown>

```sh
docker secret create runhold_agent_config agent.yaml
docker stack deploy -c runhold-stack.yaml runhold
```

</div>

[Getting started](getting-started.md#deploy-on-docker-swarm) has both files and the controller
config. No Swarm? Run it on [a single Compose host](getting-started.md#deploy-on-a-compose-host).
