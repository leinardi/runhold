---
title: Home
template: home.html
hide: [navigation, toc]
home:
  tagline: IaC-safe runtime console for Docker Swarm and Docker Compose, for environments where deployments are managed outside the UI.
  logo: assets/favicon.svg
  actions:
    - { text: Get started, link: getting-started/, primary: true }
    - { text: GitHub, link: https://github.com/leinardi/runhold }
---

<div class="rdt-showcase" markdown>

![The dashboard: the inventory strip, the problems and the recent activity](assets/screenshots/dashboard-light.png#only-light)
![The dashboard: the inventory strip, the problems and the recent activity](assets/screenshots/dashboard-dark.png#only-dark)

</div>

<div class="rdt-install" markdown>

```sh
docker secret create runhold_agent_config agent.yaml
docker stack deploy -c runhold-stack.yaml runhold
```

</div>

## Features

<div class="grid cards" markdown>

- :lucide-layout-dashboard:{ .lg }

    **Swarm and Compose in one console**

    Nodes, services, tasks, containers, logs and metrics from every Docker host, reported by one
    agent per node that dials out and listens on no port.

- :lucide-shield-check:{ .lg }

    **Runtime actions, never declared intent**

    Restart, remove, a terminal and same-reference digest refresh. Runhold never edits service
    specs, Compose files, image tags, environment or labels.

- :lucide-calendar-clock:{ .lg }

    **Scheduled maintenance**

    Digest refresh, image scans and prune on cron schedules, with a prune plan to review first, a
    protect label, and one lock per job type.

- :lucide-scroll-text:{ .lg }

    **Every change audited**

    Each mutating action records who did what to which target, and the outcome; audit events can
    stream to a webhook or syslog sink.

</div>

## Screenshots

The screenshots come from the console's demo build, on fixture data. Open one to see the whole page.

<div class="grid screenshots" markdown>

[![Workloads: Swarm services and Compose projects in one list](assets/screenshots/workloads-light.png#only-light)](assets/screenshots/workloads-light.png)
[![Workloads: Swarm services and Compose projects in one list](assets/screenshots/workloads-dark.png#only-dark)](assets/screenshots/workloads-dark.png)

[![A workload's detail: its tasks, image and recent activity](assets/screenshots/workload-detail-light.png#only-light)](assets/screenshots/workload-detail-light.png)
[![A workload's detail: its tasks, image and recent activity](assets/screenshots/workload-detail-dark.png#only-dark)](assets/screenshots/workload-detail-dark.png)

[![Containers: every runtime instance with its image, update state and node](assets/screenshots/containers-light.png#only-light)](assets/screenshots/containers-light.png)
[![Containers: every runtime instance with its image, update state and node](assets/screenshots/containers-dark.png#only-dark)](assets/screenshots/containers-dark.png)

[![Nodes: health, disk, reclaimable space and agent connectivity](assets/screenshots/nodes-light.png#only-light)](assets/screenshots/nodes-light.png)
[![Nodes: health, disk, reclaimable space and agent connectivity](assets/screenshots/nodes-dark.png#only-dark)](assets/screenshots/nodes-dark.png)

[![Resources: networks, volumes, configs, secrets and images, with what is safe to remove](assets/screenshots/resources-light.png#only-light)](assets/screenshots/resources-light.png)
[![Resources: networks, volumes, configs, secrets and images, with what is safe to remove](assets/screenshots/resources-dark.png#only-dark)](assets/screenshots/resources-dark.png)

[![Maintenance: the scheduled jobs and their last runs](assets/screenshots/maintenance-light.png#only-light)](assets/screenshots/maintenance-light.png)
[![Maintenance: the scheduled jobs and their last runs](assets/screenshots/maintenance-dark.png#only-dark)](assets/screenshots/maintenance-dark.png)

</div>
