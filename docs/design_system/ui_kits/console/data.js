/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

/* DriftLock console — mock data (attached to window.DL)
   Aligned to the canonical UI specs (navigation / workloads / dashboard /
   activity / nodes / resources). "Workload" is the user-facing unit; it groups
   the underlying Swarm service / task / container observability objects. */
window.DL = (function() {
  const nodes = [
    {
      id: "castor",
      role: "manager",
      swarm: "ready",
      agent: "online",
      lastSeen: "now",
      cpu: 0.34,
      mem: 0.52,
      services: 4,
      containers: 9,
      leader: true,
      addr: "10.0.1.11",
      engine: "27.3",
      disk: { total: "120 GB", used: "64 GB", reclaimable: "8.2 GB" },
      prune: {
        containers: [6, "0.4 GB"],
        images: [21, "6.1 GB"],
        buildcache: [0, "1.4 GB"],
        networks: [3, "—"],
        volumes: [2, "0.3 GB"],
        total: "8.2 GB"
      }
    },
    {
      id: "pollux",
      role: "worker",
      swarm: "ready",
      agent: "online",
      lastSeen: "now",
      cpu: 0.61,
      mem: 0.74,
      services: 3,
      containers: 7,
      leader: false,
      addr: "10.0.1.12",
      engine: "27.3",
      disk: { total: "120 GB", used: "88 GB", reclaimable: "2.1 GB" },
      prune: {
        containers: [3, "0.2 GB"],
        images: [8, "1.5 GB"],
        buildcache: [0, "0.3 GB"],
        networks: [1, "—"],
        volumes: [1, "0.1 GB"],
        total: "2.1 GB"
      }
    },
    {
      id: "helios",
      role: "worker",
      swarm: "ready",
      agent: "offline",
      lastSeen: "6m ago",
      cpu: 0.18,
      mem: 0.40,
      services: 2,
      containers: 5,
      leader: false,
      addr: "10.0.1.13",
      engine: "27.3",
      note: "Agent unreachable — inventory below is last-known and may be stale",
      disk: { total: "120 GB", used: "—", reclaimable: "—" },
      prune: null
    }
  ];

  /* Workloads. Fields:
       type   : Swarm | Compose | Standalone
       status : running | failed | paused | pending        (runtime state)
       update : current | available | major | pinned | monitor | registry-auth (image/update policy outcome)
       flags  : runtime-drift badge keys (rollback-detected, agent-offline, unmanaged…)
       major  : [from, to] when update === "major"            */
  const workloads = [
    {
      id: "traefik",
      type: "Swarm",
      status: "running",
      update: "available",
      image: "dhi.io/traefik:3",
      replicas: [2, 2],
      nodes: ["castor", "pollux"],
      declared: "sha256:8be4471aa…d9c2",
      running: "sha256:e21097bb4…44a8",
      remote: "sha256:7af3320dd…11ac",
      cpu: 0.143,
      mem: "98 MiB",
      lastAction: "restarted 14m ago",
      flags: ["rollback-detected"],
      logDriver: "json-file",
      logsAvailable: true,
      forensics: {
        declaredRef: "dhi.io/traefik:3", resolvedDigest: "sha256:e21097bb4…44a8", previousImage: "sha256:8be4471aa…d9c2",
        updateState: "rollback completed", updateMsg: "Update paused after task failures, then rolled back to the previous spec",
        lastStart: "2026-05-31 13:46:02 UTC", lastEnd: "2026-05-31 13:47:51 UTC", rollback: true,
        failures: [{ task: "traefik.2", node: "pollux", reason: "task rejected · health check failed" }]
      }
    },
    {
      id: "prometheus", type: "Compose", status: "running", update: "current", image: "prom/prometheus:v3", replicas: [1, 1], nodes: ["pollux"],
      declared: "sha256:5f0d7c93b…aa10", running: "sha256:5f0d7c93b…aa10", cpu: 0.052, mem: "612 MiB", lastAction: "—",
      flags: [], logDriver: "json-file", logsAvailable: true, compose: "monitoring"
    },
    {
      id: "qbittorrent", type: "Swarm", status: "running", update: "pinned", image: "qbittorrent:5.1.4", replicas: [1, 1], nodes: ["castor"],
      declared: "sha256:9f2a1c7b4e…e4a0", running: "sha256:9f2a1c7b4e…e4a0", cpu: 0.124, mem: "218 MiB", lastAction: "—",
      flags: [], logDriver: "json-file", logsAvailable: true,
      releases: ["5.1.5 available", "5.2.0 available"]
    },
    {
      id: "jellyfin", type: "Compose", status: "running", update: "current", image: "jellyfin/jellyfin:10.9", replicas: [1, 1], nodes: ["pollux"],
      declared: "sha256:7d10ba22c…91fe", running: "sha256:7d10ba22c…91fe", cpu: 0.087, mem: "164 MiB", lastAction: "shell opened 31m ago",
      flags: [], logDriver: "json-file", logsAvailable: true, compose: "media"
    },
    {
      id: "postgres", type: "Swarm", status: "running", update: "current", image: "postgres:16.2", replicas: [1, 1], nodes: ["castor"],
      declared: "sha256:5f0d7c93b…aa10", running: "sha256:5f0d7c93b…aa10", cpu: 0.052, mem: "612 MiB", lastAction: "—",
      flags: [], logDriver: "json-file", logsAvailable: true
    },
    {
      id: "redis-cache",
      type: "Swarm",
      status: "failed",
      update: "major",
      major: ["7.2", "7.4"],
      image: "redis:7.2",
      replicas: [0, 1],
      nodes: ["helios"],
      declared: "sha256:c4e8810ff…2a31",
      running: "—",
      cpu: 0,
      mem: "—",
      lastAction: "task failed 2m ago",
      flags: ["agent-offline"],
      stale: true,
      lastSeen: "6m ago",
      logDriver: "json-file",
      logsAvailable: true,
      health: "task exited · OOMKilled"
    },
    {
      id: "rabbitmq", type: "Compose", status: "running", update: "current", image: "rabbitmq:3.13-management", replicas: [1, 1], nodes: ["helios"],
      declared: "sha256:2cc9f5e70…b8d4", running: "sha256:2cc9f5e70…b8d4", cpu: 0.061, mem: "276 MiB", lastAction: "—",
      stale: true, lastSeen: "6m ago", flags: [], logDriver: "syslog", logsAvailable: false, compose: "messaging"
    },
    {
      id: "speedtest", type: "Standalone", status: "running", update: "monitor", image: "openspeedtest/latest", replicas: [1, 1], nodes: ["castor"],
      declared: "—", running: "sha256:1c0ab7711…77de", cpu: 0.004, mem: "32 MiB", lastAction: "—",
      flags: ["unmanaged"], logDriver: "json-file", logsAvailable: true
    }
  ];

  const tasks = {
    traefik: [
      { slot: "traefik.1", node: "castor", state: "running", since: "14m", digest: "sha256:e21097bb4…44a8" },
      { slot: "traefik.2", node: "pollux", state: "running", since: "14m", digest: "sha256:e21097bb4…44a8" }
    ],
    "redis-cache": [
      { slot: "redis-cache.1", node: "helios", state: "failed", since: "2m", digest: "—", err: "exit 1 · OOMKilled" }
    ]
  };

  /* Containers — instance-scoped, the escape hatch behind Workloads. */
  const containers = [
    {
      id: "traefik.1.x8d4f2",
      workload: "traefik",
      owner: "Swarm service",
      node: "castor",
      state: "running",
      image: "dhi.io/traefik:3",
      since: "14m"
    },
    {
      id: "traefik.2.k1m9c7",
      workload: "traefik",
      owner: "Swarm service",
      node: "pollux",
      state: "running",
      image: "dhi.io/traefik:3",
      since: "14m"
    },
    {
      id: "prometheus-server.1",
      workload: "prometheus",
      owner: "Compose service",
      node: "pollux",
      state: "running",
      image: "prom/prometheus:v3",
      since: "3h"
    },
    {
      id: "jellyfin.1",
      workload: "jellyfin",
      owner: "Compose service",
      node: "pollux",
      state: "running",
      image: "jellyfin/jellyfin:10.9",
      since: "2d"
    },
    {
      id: "redis-cache.1.b3f0aa",
      workload: "redis-cache",
      owner: "Swarm service",
      node: "helios",
      state: "failed",
      image: "redis:7.2",
      since: "—",
      err: "OOMKilled"
    },
    {
      id: "open-speed-test",
      workload: "speedtest",
      owner: "Standalone container",
      node: "castor",
      state: "running",
      image: "openspeedtest/latest",
      since: "9d"
    }
  ];

  /* Resources — non-primary Docker objects, grouped per resources.md. */
  const resources = {
    networks: [
      { name: "ingress", driver: "overlay", scope: "swarm", attachable: false, internal: false, usedBy: 4, removable: false },
      { name: "media_default", driver: "bridge", scope: "local", attachable: true, internal: false, usedBy: 2, removable: false },
      { name: "tmp_buildx", driver: "bridge", scope: "local", attachable: true, internal: false, usedBy: 0, removable: true }
    ],
    volumes: [
      {
        name: "pg_data",
        driver: "local",
        mountpoint: "/var/lib/docker/volumes/pg_data/_data",
        usedBy: 1,
        lastUsed: "now",
        protected: true,
        reclaim: false
      },
      {
        name: "jellyfin_config",
        driver: "local",
        mountpoint: "/var/lib/docker/volumes/jellyfin_config/_data",
        usedBy: 1,
        lastUsed: "now",
        protected: false,
        reclaim: false
      },
      {
        name: "old_cache_2024",
        driver: "local",
        mountpoint: "/var/lib/docker/volumes/old_cache_2024/_data",
        usedBy: 0,
        lastUsed: "94d ago",
        protected: false,
        reclaim: true
      }
    ],
    configs: [
      { name: "traefik_static", created: "12d ago", usedBy: 1, labels: ["com.docker.stack.namespace=edge"], removable: false },
      { name: "promtail_legacy", created: "210d ago", usedBy: 0, labels: [], removable: true }
    ],
    secrets: [
      { name: "registry_token", created: "30d ago", usedBy: 3, removable: false },
      { name: "smtp_password", created: "30d ago", usedBy: 1, removable: false }
    ],
    images: [
      {
        ref: "dhi.io/traefik:3",
        digest: "sha256:e21097bb4…44a8",
        size: "184 MB",
        platform: "linux/amd64",
        usedBy: 1,
        update: "available",
        policy: "Auto-refresh"
      },
      {
        ref: "redis:7.2",
        digest: "sha256:c4e8810ff…2a31",
        size: "41 MB",
        platform: "linux/amd64",
        usedBy: 1,
        update: "major",
        from: "7.2",
        to: "7.4",
        policy: "Auto-refresh"
      },
      {
        ref: "postgres:16.2",
        digest: "sha256:5f0d7c93b…aa10",
        size: "438 MB",
        platform: "linux/amd64",
        usedBy: 1,
        update: "current",
        policy: "Auto-refresh"
      },
      {
        ref: "qbittorrent:5.1.4",
        digest: "sha256:9f2a1c7b4…e4a0",
        size: "122 MB",
        platform: "linux/amd64",
        usedBy: 1,
        update: "pinned",
        policy: "Pinned"
      },
      {
        ref: "ghcr.io/acme/internal-api:2.4",
        digest: "—",
        size: "—",
        platform: "linux/arm64",
        usedBy: 1,
        update: "registry-auth",
        policy: "Auto-refresh"
      }
    ]
  };

  /* Event timeline — merges Docker events, task state changes, DriftLock
     operations, notifications, and audit entries. `src` is the lane. */
  const timeline = {
    traefik: [
      { t: "13:47:51", kind: "ok", src: "task", text: "Rollback completed · 2 tasks healthy on previous spec" },
      { t: "13:47:20", kind: "danger", src: "event", text: "Rollback started" },
      { t: "13:47:02", kind: "danger", src: "task", text: "Task traefik.2 rejected on pollux · health check failed" },
      { t: "13:46:40", kind: "warn", src: "event", text: "Update paused · max failure ratio exceeded" },
      { t: "13:46:02", kind: "info", src: "op", text: "Manual restart by roberto (rolling · 2 tasks)" },
      { t: "13:45:58", kind: "info", src: "audit", text: "service_restart recorded · actor roberto" }
    ],
    "redis-cache": [
      { t: "14:00:11", kind: "danger", src: "task", text: "Task redis-cache.1 exited · OOMKilled" },
      { t: "13:54:02", kind: "warn", src: "notify", text: "Agent on helios offline · state may be stale" }
    ]
  };

  /* Maintenance jobs — grouped by category per maintenance.md (digest-refresh /
     scan / prune). Each job carries a schedule state and a last-run record;
     the run's outcome lives on lastRun, never conflated with the schedule state. */
  const maintenance = [
    {
      id: "image-check", category: "digest-refresh", name: "Nightly image digest refresh", schedule: "Daily · 02:00 UTC", scope: "All workloads",
      state: "enabled", next: "in 11h", configSource: "/config/driftlock.yaml",
      lastRun: { at: "2026-05-31 02:00", outcome: "ok", detail: "42 scanned · 1 digest refreshed · 1 new major · 1 pinned skipped" }
    },
    {
      id: "image-scan", category: "scan", name: "Scan images (monitor-only)", schedule: "Daily · 08:30 UTC", scope: "All workloads",
      state: "enabled", next: "in 6h", configSource: "/config/driftlock.yaml",
      lastRun: { at: "2026-05-31 08:31", outcome: "warn", detail: "Partial — couldn’t reach helios · agent offline; 1 workload skipped" }
    },
    {
      id: "prune", category: "prune", name: "Weekly prune", schedule: "Weekly · Sun 04:30 UTC", scope: "All nodes · volumes=false",
      state: "enabled", next: "in 4d", configSource: "/config/driftlock.yaml",
      lastRun: { at: "2026-05-25 04:30", outcome: "ok", detail: "Reclaimed 1.84 GB · 12 containers · 31 images" }
    }
  ];

  /* Recent runs — the cross-job execution history (maintenance.md § Recent runs). */
  const maintenanceRuns = [
    {
      t: "2026-05-31 08:31",
      job: "Scan images (monitor-only)",
      outcome: "warn",
      detail: "Partial — helios unreachable; 1 workload skipped",
      duration: "0:12"
    },
    {
      t: "2026-05-31 02:00",
      job: "Nightly image digest refresh",
      outcome: "ok",
      detail: "42 scanned · 1 refreshed · 1 pinned skipped",
      duration: "0:42"
    },
    { t: "2026-05-30 08:30", job: "Scan images (monitor-only)", outcome: "ok", detail: "42 scanned · 0 changes (monitor-only)", duration: "0:11" },
    { t: "2026-05-25 04:30", job: "Weekly prune", outcome: "ok", detail: "Reclaimed 1.84 GB across 3 nodes", duration: "1:07" }
  ];

  /* Activity (audit/event log). Canonical format: YYYY-MM-DD HH:MM · actor ·
     action_type (snake_case) · target · result detail — the timestamp matches
     the Recent-runs table so the two surfaces read identically. Each row links
     to its entry. */
  const activity = [
    {
      t: "2026-06-03 14:01",
      actor: "roberto",
      action: "image_digest_refresh",
      target: "traefik",
      node: "castor",
      trigger: "manual",
      result: "ok",
      detail: "updated sha256:8be4… → sha256:e210…"
    },
    {
      t: "2026-06-03 13:46",
      actor: "roberto",
      action: "service_restart",
      target: "traefik",
      node: "castor",
      trigger: "manual",
      result: "ok",
      detail: "rolling · 2 tasks"
    },
    {
      t: "2026-06-03 11:20",
      actor: "scheduler",
      action: "node_prune",
      target: "pollux",
      node: "pollux",
      trigger: "scheduled",
      result: "ok",
      detail: "reclaimed 1.84 GB"
    },
    {
      t: "2026-06-03 10:58",
      actor: "ada",
      action: "container_remove",
      target: "redis-cache.1",
      node: "helios",
      trigger: "manual",
      result: "ok",
      detail: "removed stopped container"
    },
    {
      t: "2026-06-03 08:31",
      actor: "scheduler",
      action: "image_scan",
      target: "helios",
      node: "helios",
      trigger: "scheduled",
      result: "warn",
      detail: "partial · agent offline · 1 skipped"
    },
    {
      t: "2026-06-03 03:30",
      actor: "roberto",
      action: "terminal_session",
      target: "jellyfin",
      node: "pollux",
      trigger: "manual",
      result: "ok",
      detail: "opened shell on pollux"
    },
    {
      t: "2026-06-03 03:01",
      actor: "scheduler",
      action: "image_digest_refresh",
      target: "qbittorrent",
      node: "castor",
      trigger: "scheduled",
      result: "skip",
      detail: "skipped: pinned tag"
    },
    {
      t: "2026-06-03 03:00",
      actor: "scheduler",
      action: "image_digest_refresh",
      target: "postgres",
      node: "castor",
      trigger: "scheduled",
      result: "ok",
      detail: "no change · digest current"
    }
  ];

  const logLines = [
    { t: "14:02:11.402", lvl: "info", msg: "172.18.0.4 - \"GET /healthz\" 200 0.4ms" },
    { t: "14:02:11.118", lvl: "info", msg: "172.18.0.9 - \"POST /v1/jobs\" 202 12.8ms" },
    { t: "14:02:10.904", lvl: "warn", msg: "queue depth 1842 above soft limit 1500" },
    { t: "14:02:10.551", lvl: "info", msg: "claimed batch id=8841 size=64" },
    { t: "14:02:10.300", lvl: "info", msg: "172.18.0.4 - \"GET /metrics\" 200 1.1ms" },
    { t: "14:02:09.873", lvl: "error", msg: "upstream cache: connection refused (redis:6379)" },
    { t: "14:02:09.402", lvl: "info", msg: "worker.2 heartbeat ok · lag 0.2s" },
    { t: "14:02:08.991", lvl: "info", msg: "claimed batch id=8840 size=64" }
  ];

  const shells = ["/bin/sh", "/bin/bash", "/busybox/sh"];

  return { nodes, workloads, tasks, containers, resources, timeline, maintenance, maintenanceRuns, activity, logLines, shells };
})();
