/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

/* Runhold console — mock data (attached to window.DL)
   Aligned to the canonical UI specs (navigation / workloads / dashboard /
   activity / nodes / resources / containers). "Workload" is the user-facing
   unit; it groups the underlying Swarm service / task / container observability
   objects. The Workload Detail + Container Detail redesign added the full
   instance-level field set (network / storage / process / limits / timing /
   image identity / logs support) and edge-case fixtures for state coverage. */
window.DL = (function() {
  const nodes = [
    {
      id: "castor",
      role: "manager",
      swarm: "ready",
      agent: "online",
      lastSeen: "now",
      cpus: 8,
      memTotal: "32 GiB",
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
      cpus: 8,
      memTotal: "32 GiB",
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
    /* Degraded — agent connected but cannot reach its local Docker daemon. Node-local
       actions blocked, same as offline (nodes.md § Agent status); inventory is frozen. */
    {
      id: "rhea",
      role: "worker",
      swarm: "ready",
      agent: "degraded",
      lastSeen: "40s ago",
      cpus: 4,
      memTotal: "16 GiB",
      services: 1,
      containers: 3,
      leader: false,
      addr: "10.0.1.14",
      engine: "27.2",
      note: "Agent cannot reach the Docker daemon — inventory below is last-known.",
      disk: { total: "120 GB", used: "51 GB", reclaimable: "3.4 GB" },
      prune: {
        containers: [2, "0.2 GB"],
        images: [5, "0.9 GB"],
        buildcache: [0, "0.1 GB"],
        networks: [1, "—"],
        volumes: [1, "0.05 GB"],
        total: "1.2 GB"
      }
    },
    {
      id: "helios",
      role: "worker",
      swarm: "ready",
      agent: "offline",
      lastSeen: "6m ago",
      cpus: 4,
      memTotal: "16 GiB",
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

  /* ---- Agents ----------------------------------------------------------------
     Enrolled agents, which are not the same set as nodes: an agent whose Docker
     daemon was unreachable from its first start never binds to a node, so it has
     no row on Nodes. The Agents inventory tile counts this list, not nodes.
       status    : online | degraded | offline
       node      : bound node id, or null when the agent never bound to one
       lastError : last Docker error the agent reported, or null               */
  /* Agents are enrolled independently of nodes — `agent-tethys` is enrolled but
     bound to no node, which is why this list is not simply derived from `nodes`
     and why Settings → Agents is the only surface that can show it at all (the
     Nodes page is keyed by node). `enrolled` is the join date; `lastSeen`
     mirrors the node heartbeat for bound agents. `version` carries the agent
     build, so controller/agent skew is visible on the fleet view. */
  const AGENT_META = {
    castor: { enrolled: "2025-11-04", version: "0.9.0" },
    pollux: { enrolled: "2025-11-04", version: "0.9.0" },
    rhea: { enrolled: "2026-01-19", version: "0.8.1" },
    helios: { enrolled: "2026-02-08", version: "0.9.0" }
  };
  const DAEMON_UNREACHABLE = "docker info: Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?";
  const agents = [
    ...nodes.map((n) => ({
      id: "agent-" + n.id,
      hostname: n.id,
      node: n.id,
      status: n.agent,
      version: AGENT_META[n.id].version,
      enrolled: AGENT_META[n.id].enrolled,
      lastSeen: n.lastSeen,
      lastError: n.agent === "degraded"
          ? DAEMON_UNREACHABLE
          : n.agent === "offline"
              ? "heartbeat timeout: no session for 6m · last transport error: read tcp 10.0.1.14:51820: connection reset by peer"
              : null
    })),
    {
      id: "agent-tethys",
      hostname: "tethys",
      node: null,
      status: "degraded",
      version: "0.9.0",
      enrolled: "2026-05-29",
      lastSeen: "2h ago",
      lastError: DAEMON_UNREACHABLE
    },
    /* A retired host: an admin withdrew its credential, so it can no longer connect. The row
       survives because the history attached to it does. `revoked` is a fact of its own, never a
       status -- the agent still reports the connection state it had when its session ended, which
       is offline -- and it is what keeps a decommissioned host out of the fleet counts and out of
       the offline alarms instead of reading as a permanent outage. */
    {
      id: "agent-iapetus",
      hostname: "iapetus",
      node: null,
      status: "offline",
      version: "0.8.1",
      enrolled: "2025-12-02",
      lastSeen: "9d ago",
      lastError: null,
      revoked: "9d ago"
    }
  ];

  /* ---- Workloads -----------------------------------------------------------
     Top-level (list) fields are unchanged; detail fields were added for the
     redesign. wl() fills sane defaults so every workload carries the full set
     the detail screen reads (no undefined access, no guessed values).
       type    : Swarm | Compose | Standalone
       status  : running | failed | paused | update-paused | pending | updating | complete
       update  : current | available | major | pinned | monitor | registry-auth
       release : ReleaseInfo (api/openapi.yaml), ABSENT unless the fixture states one —
                 no release object and status "none" are different claims: one is
                 "Runhold has no answer for this reference", the other is "the
                 repository publishes nothing newer". Release DETECTION, informational
                 only (principles.md 2.4). { status, runningTag, latestPatch,
                 latestMinor, latestMajor, candidates[], policySource,
                 failureClass?, failureDetail? }. status: none | patch-available |
                 minor-available | major-available | scheme-not-understood |
                 check-failed | digest-pinned | disabled.
                 Distinct from `update`: `update` is what Runhold may DO to the
                 declared reference; `release` is only what the repository has
                 published. project = compose || stack (null for standalone).
       mode    : replicated | global | job        (Swarm task mode)
       flags   : runtime condition badge keys
       pinKind : "semver" | "digest"              (how an image is pinned)
       noShell : true → distroless image, terminal has no shell             */
  const wl = (o) => Object.assign({
    serviceId: "—", stack: null, mode: "replicated", constraints: [],
    ports: [], networks: [], mounts: [], envNames: [], labels: {},
    configs: [], secrets: [], imageId: "—", platform: "linux/amd64",
    created: "—", logDriver: "json-file", logsAvailable: true,
    flags: [], cpu: 0, mem: "—", lastAction: "—", refreshHistory: []
  }, o);

  const workloads = [
    wl({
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
      serviceId: "x7k2p9d4m1qa",
      stack: "edge",
      mode: "replicated",
      created: "2026-04-02",
      imageId: "sha256:a91e7c…",
      platform: "linux/amd64",
      constraints: ["node.role == worker", "node.labels.tier == edge"],
      ports: [{ published: 80, target: 80, proto: "tcp" }, { published: 443, target: 443, proto: "tcp" }],
      networks: ["ingress", "edge_proxy"],
      mounts: [{ type: "bind", src: "/var/run/docker.sock", dest: "/var/run/docker.sock", ro: true }, {
        type: "volume",
        src: "traefik_acme",
        dest: "/acme",
        ro: false
      }],
      envNames: ["TRAEFIK_API_DASHBOARD", "TRAEFIK_LOG_LEVEL", "CF_DNS_API_TOKEN"],
      configs: ["traefik_static"],
      secrets: ["cf_dns_token"],
      labels: {
        "com.docker.stack.namespace": "edge", "traefik.enable": "true",
        "runhold.group": "edge", "runhold.description": "Public entrypoint — TLS termination and routing"
      },
      forensics: {
        declaredRef: "dhi.io/traefik:3", resolvedDigest: "sha256:e21097bb4…44a8", previousImage: "sha256:8be4471aa…d9c2",
        updateState: "rollback completed", updateMsg: "Update paused after task failures, then rolled back to the previous spec",
        lastStart: "2026-05-31 13:46:02 UTC", lastEnd: "2026-05-31 13:47:51 UTC", rollback: true, rollbackPhase: "completed",
        failures: [{ task: "traefik.2", node: "pollux", reason: "task rejected · health check failed" }]
      },
      /* Digest refresh runs against this service, newest first — the shape of GET
         /api/services/{id}/refresh-history (RefreshRun). The 14:01 run is the activity row of the
         same time; t is UTC. */
      refreshHistory: [
        {
          t: "2026-06-03 14:01", outcome: "applied", actor: "roberto",
          oldDigest: "sha256:8be4d1b1a31cbb1bb9b34a4d1f8a8e3d2c0b9a87665544332211ffeeddccbbaa",
          newDigest: "sha256:e2109b0d3c4a5f6e7d8c9b0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e"
        },
        { t: "2026-06-03 02:00", outcome: "skipped", actor: "scheduler" },
        {
          t: "2026-06-02 02:00", outcome: "failed", actor: "scheduler",
          failureDetail: "dial tcp: lookup dhi.io: i/o timeout"
        }
      ]
    }),
    wl({
      id: "prometheus",
      release: {
        status: "patch-available", runningTag: "v3.0.0", latestPatch: "v3.0.4",
        candidates: [{ tag: "v3.0.4", kind: "patch" }], policySource: "default"
      },
      type: "Compose",
      status: "running",
      update: "current",
      image: "prom/prometheus:v3",
      replicas: [1, 1],
      nodes: ["pollux"],
      declared: "sha256:5f0d7c93b…aa10",
      running: "sha256:5f0d7c93b…aa10",
      cpu: 0.052,
      mem: "612 MiB",
      lastAction: "—",
      compose: "monitoring",
      composeService: "prometheus",
      created: "2026-03-18",
      imageId: "sha256:3d9b41…",
      ports: [{ published: 9090, target: 9090, proto: "tcp" }],
      networks: ["monitoring_default"],
      mounts: [{ type: "volume", src: "prom_data", dest: "/prometheus", ro: false }, {
        type: "bind",
        src: "./prometheus.yml",
        dest: "/etc/prometheus/prometheus.yml",
        ro: true
      }],
      envNames: ["TZ"],
      // The runhold.* labels its container declares, lifted onto the workload as the server does.
      labels: {
        "com.docker.compose.project": "monitoring", "com.docker.compose.service": "prometheus",
        "runhold.group": "observability", "runhold.description": "Metrics store for the cluster dashboards"
      }
    }),
    wl({
      id: "qbittorrent",
      release: {
        status: "minor-available", runningTag: "5.1.4", latestPatch: "5.1.5", latestMinor: "5.2.0",
        candidates: [{ tag: "5.2.0", kind: "minor" }, { tag: "5.1.5", kind: "patch" }], policySource: "default"
      },
      type: "Swarm",
      status: "running",
      update: "pinned",
      image: "qbittorrent:5.1.4",
      replicas: [1, 1],
      nodes: ["castor"],
      declared: "sha256:9f2a1c7b4e…e4a0",
      running: "sha256:9f2a1c7b4e…e4a0",
      cpu: 0.124,
      mem: "218 MiB",
      lastAction: "—",
      serviceId: "q8b3t7r1n5xy",
      pinKind: "semver",
      created: "2026-02-09",
      imageId: "sha256:7c4a02…",
      ports: [{ published: 8080, target: 8080, proto: "tcp" }, { published: 6881, target: 6881, proto: "tcp" }],
      networks: ["media_default"],
      mounts: [{ type: "volume", src: "qbt_config", dest: "/config", ro: false }, {
        type: "volume",
        src: "downloads",
        dest: "/downloads",
        ro: false
      }]
    }),
    wl({
      id: "jellyfin", type: "Compose", status: "running", update: "available", image: "jellyfin/jellyfin:10.9", replicas: [1, 1], nodes: ["pollux"],
      declared: "sha256:7d10ba22c…91fe", running: "sha256:7d10ba22c…91fe", remote: "sha256:0c4ee81fa…35b7",
      cpu: 0.087, mem: "164 MiB", lastAction: "shell opened 31m ago",
      compose: "media", composeService: "jellyfin", created: "2026-01-22",
      imageId: "sha256:b1d7e9…", ports: [{ published: 8096, target: 8096, proto: "tcp" }], networks: ["media_default"],
      mounts: [{ type: "volume", src: "jellyfin_config", dest: "/config", ro: false }, { type: "bind", src: "/srv/media", dest: "/media", ro: true }],
      envNames: ["JELLYFIN_PublishedServerUrl"], labels: { "com.docker.compose.project": "media", "com.docker.compose.service": "jellyfin" },
      release: {
        status: "check-failed",
        runningTag: "10.9",
        candidates: [],
        policySource: "default",
        failureClass: "rate_limited",
        failureDetail: "registry asked for a backoff before the tag list could be read"
      }
    }),
    wl({
      id: "postgres",
      release: {
        status: "major-available", runningTag: "16.2", latestMajor: "17.0",
        candidates: [{ tag: "17.0", kind: "major" }], policySource: "default"
      },
      type: "Swarm",
      status: "running",
      update: "major",
      major: ["16.2", "17.0"],
      image: "postgres:16.2",
      replicas: [1, 1],
      nodes: ["castor"],
      declared: "sha256:5f0d7c93b…aa10",
      running: "sha256:5f0d7c93b…aa10",
      cpu: 0.052,
      mem: "612 MiB",
      lastAction: "—",
      serviceId: "p5g1s9q2l8db",
      stack: "core",
      created: "2026-01-04",
      imageId: "sha256:2e88af…",
      networks: ["core_default"],
      mounts: [{ type: "volume", src: "pg_data", dest: "/var/lib/postgresql/data", ro: false }],
      envNames: ["POSTGRES_DB", "POSTGRES_USER", "POSTGRES_PASSWORD"],
      secrets: ["pg_password"],
      labels: { "com.docker.stack.namespace": "core" }
    }),
    wl({
      id: "redis-cache",
      release: {
        status: "major-available", runningTag: "7.2", latestMajor: "7.4",
        candidates: [{ tag: "7.4", kind: "major" }], policySource: "default"
      },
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
      health: "task exited · OOMKilled",
      forensics: {
        declaredRef: "redis:7.2", resolvedDigest: "—", previousImage: "—",
        updateState: "failed", updateMsg: "Task exited before reaching running state",
        lastStart: "2026-06-03 13:58:11 UTC", lastEnd: "2026-06-03 13:58:13 UTC",
        rollback: false, rollbackPhase: null,
        failures: [{ task: "redis-cache.1", node: "helios", reason: "task exited · OOMKilled" }]
      },
      serviceId: "r3d1s5c9a2ch",
      stack: "core",
      created: "2026-01-04",
      imageId: "sha256:c4e881…",
      networks: ["core_default"],
      mounts: [{ type: "volume", src: "redis_data", dest: "/data", ro: false }],
      envNames: ["REDIS_MAXMEMORY"],
      labels: { "com.docker.stack.namespace": "core" }
    }),
    wl({
      id: "rabbitmq",
      release: {
        status: "minor-available", runningTag: "3.13", latestMinor: "4.1",
        candidates: [{ tag: "4.1", kind: "minor" }], policySource: "default"
      },
      type: "Compose",
      status: "running",
      update: "current",
      image: "rabbitmq:3.13-management",
      replicas: [1, 1],
      nodes: ["helios"],
      declared: "sha256:2cc9f5e70…b8d4",
      running: "sha256:2cc9f5e70…b8d4",
      cpu: 0.061,
      mem: "276 MiB",
      lastAction: "—",
      stale: true,
      lastSeen: "6m ago",
      logDriver: "syslog",
      logsAvailable: false,
      compose: "messaging",
      composeService: "rabbitmq",
      created: "2026-02-28",
      imageId: "sha256:5af0c2…",
      ports: [{ published: 5672, target: 5672, proto: "tcp" }, { published: 15672, target: 15672, proto: "tcp" }],
      networks: ["messaging_default"],
      mounts: [{ type: "volume", src: "rabbit_data", dest: "/var/lib/rabbitmq", ro: false }],
      envNames: ["RABBITMQ_DEFAULT_USER", "RABBITMQ_DEFAULT_PASS"],
      labels: { "com.docker.compose.project": "messaging", "com.docker.compose.service": "rabbitmq" }
    }),
    wl({
      id: "open-speed-test",
      release: { status: "scheme-not-understood", runningTag: "latest", candidates: [], policySource: "default" },
      type: "Standalone",
      status: "running",
      update: "monitor",
      image: "openspeedtest/latest",
      replicas: [1, 1],
      nodes: ["castor"],
      declared: "—",
      running: "sha256:1c0ab7711…77de",
      cpu: 0.004,
      mem: "32 MiB",
      lastAction: "—",
      created: "2026-05-20",
      imageId: "sha256:1c0ab7…",
      ports: [{ published: 3000, target: 3000, proto: "tcp" }],
      networks: ["bridge"],
      mounts: [],
      envNames: [],
      labels: {}
    }),

    /* ---- Edge-case fixtures (state coverage) ---- */
    /* Updating — a rolling update in flight. One task is on the new spec, one is
       still starting → desired state (running) differs from current (starting). */
    wl({
      id: "api-gateway",
      release: {
        status: "minor-available", runningTag: "1.8", latestMinor: "1.9",
        candidates: [{ tag: "1.9", kind: "minor" }], policySource: "default"
      },
      type: "Swarm",
      status: "updating",
      update: "current",
      image: "ghcr.io/acme/gateway:1.8",
      replicas: [2, 3],
      nodes: ["castor", "pollux"],
      declared: "sha256:0a44ee19c…7b2c",
      running: "sha256:0a44ee19c…7b2c",
      cpu: 0.211,
      mem: "340 MiB",
      lastAction: "rolling update started 40s ago",
      serviceId: "g4w9y2a7e3tk",
      stack: "edge",
      created: "2026-04-30",
      imageId: "sha256:0a44ee…",
      constraints: ["node.role == worker"],
      ports: [{ published: 8088, target: 8088, proto: "tcp" }],
      networks: ["ingress", "edge_proxy"],
      mounts: [{ type: "volume", src: "gw_cache", dest: "/var/cache/gw", ro: false }],
      envNames: ["GW_UPSTREAMS", "GW_LOG_FORMAT"],
      configs: ["gateway_routes"],
      labels: { "com.docker.stack.namespace": "edge" },
      forensics: {
        declaredRef: "ghcr.io/acme/gateway:1.8", resolvedDigest: "sha256:0a44ee19c…7b2c", previousImage: "sha256:f1c0d8a44…9e7a",
        updateState: "updating", updateMsg: "Rolling task recreation in progress · 2 of 3 tasks on the new spec",
        lastStart: "2026-06-03 14:00:31 UTC", lastEnd: "—", rollback: false, rollbackPhase: null, failures: []
      }
    }),
    /* Rollback paused — Swarm stopped mid-rollback after the failure ratio was hit.
       `update-paused` (warn) is distinct from `paused` (neutral · docker pause). */
    wl({
      id: "payments",
      type: "Swarm",
      status: "update-paused",
      update: "available",
      image: "ghcr.io/acme/payments:4",
      replicas: [1, 2],
      nodes: ["castor"],
      declared: "sha256:b7790aa12…3f4d",
      running: "sha256:c2218bd55…8a01",
      remote: "sha256:e90fa1c77…22bd",
      cpu: 0.064,
      mem: "190 MiB",
      lastAction: "rollback paused 5m ago",
      flags: ["rollback-detected"],
      serviceId: "p2y8m4e1n7ts",
      stack: "core",
      created: "2026-03-11",
      imageId: "sha256:c2218b…",
      constraints: [],
      ports: [{ published: 9100, target: 9100, proto: "tcp" }],
      networks: ["core_default"],
      mounts: [],
      envNames: ["PAY_PROVIDER", "PAY_WEBHOOK_SECRET"],
      secrets: ["pay_webhook_secret"],
      labels: { "com.docker.stack.namespace": "core" },
      forensics: {
        declaredRef: "ghcr.io/acme/payments:4",
        resolvedDigest: "sha256:c2218bd55…8a01",
        previousImage: "sha256:b7790aa12…3f4d",
        updateState: "rollback paused",
        updateMsg: "Rollback paused — max failure ratio exceeded before all tasks reverted. 1 task still on the failed spec.",
        lastStart: "2026-06-03 13:55:10 UTC",
        lastEnd: "—",
        rollback: true,
        rollbackPhase: "paused",
        failures: [{ task: "payments.2", node: "pollux", reason: "task failed · exit 1 · migrations error" }]
      }
    }),
    /* Registry auth/platform failure — image check could not authenticate; the
       declared image is arm64 while the cluster runs amd64. */
    wl({
      id: "internal-api",
      release: {
        status: "check-failed", runningTag: "2.4", candidates: [], policySource: "default",
        failureClass: "auth", failureDetail: "registry rejected the credential before the tag list could be read"
      },
      type: "Swarm",
      status: "running",
      update: "registry-auth",
      image: "ghcr.io/acme/internal-api:2.4",
      replicas: [1, 1],
      nodes: ["castor"],
      declared: "sha256:6612da09f…0c5e",
      running: "sha256:6612da09f…0c5e",
      cpu: 0.038,
      mem: "126 MiB",
      lastAction: "image check failed 6h ago",
      serviceId: "i9n2t5e8r1ap",
      stack: "core",
      created: "2026-05-02",
      platform: "linux/arm64",
      imageId: "sha256:6612da…",
      registryError: "401 Unauthorized — token expired for ghcr.io/acme",
      networks: ["core_default"],
      envNames: ["API_BASE_URL"],
      secrets: ["registry_token"],
      labels: { "com.docker.stack.namespace": "core" }
    }),
    /* Digest-pinned (immutable) — the declared reference is a digest, so no
       same-reference refresh is even possible. */
    wl({
      id: "vault",
      release: { status: "digest-pinned", runningTag: "—", candidates: [], policySource: "default" },
      type: "Swarm",
      status: "running",
      update: "pinned",
      image: "hashicorp/vault@sha256:44e1c9…f0",
      replicas: [1, 1],
      nodes: ["castor"],
      declared: "sha256:44e1c90bb…a3f0",
      running: "sha256:44e1c90bb…a3f0",
      cpu: 0.021,
      mem: "88 MiB",
      lastAction: "—",
      serviceId: "v4u1l7t9s2ec",
      stack: "core",
      pinKind: "digest",
      created: "2026-01-04",
      imageId: "sha256:44e1c9…",
      ports: [{ published: 8200, target: 8200, proto: "tcp" }],
      networks: ["core_default"],
      mounts: [{ type: "volume", src: "vault_data", dest: "/vault/data", ro: false }],
      envNames: ["VAULT_ADDR"],
      secrets: ["vault_unseal_key"],
      labels: { "com.docker.stack.namespace": "core" }
    }),
    /* Swarm job mode — run-to-completion, not a long-lived service. */
    wl({
      id: "backup-runner",
      type: "Swarm",
      status: "complete",
      update: "current",
      image: "ghcr.io/acme/backup:2.1",
      replicas: [0, 1],
      nodes: ["castor"],
      declared: "sha256:3ab77c01e…9d22",
      running: "sha256:3ab77c01e…9d22",
      cpu: 0,
      mem: "—",
      lastAction: "job completed 1h ago",
      serviceId: "b8a2c5k7r1un",
      stack: "core",
      mode: "job",
      created: "2026-05-28",
      imageId: "sha256:3ab77c…",
      networks: ["core_default"],
      mounts: [{ type: "volume", src: "pg_data", dest: "/backup/pg", ro: true }],
      envNames: ["BACKUP_TARGET", "BACKUP_RETENTION"],
      labels: { "com.docker.stack.namespace": "core", "com.docker.stack.job": "true" }
    }),
    /* Distroless / no-shell — terminal cannot attach a shell; not a failure. On
       the degraded node so degraded telemetry shows too. */
    wl({
      id: "coredns",
      release: {
        status: "patch-available", runningTag: "1.11", latestPatch: "1.11.3",
        candidates: [{ tag: "1.11.3", kind: "patch" }], policySource: "default"
      },
      type: "Compose",
      status: "running",
      update: "current",
      image: "gcr.io/coredns/coredns:1.11",
      replicas: [1, 1],
      nodes: ["rhea"],
      declared: "sha256:91be40dd2…7c08",
      running: "sha256:91be40dd2…7c08",
      cpu: 0.009,
      mem: "24 MiB",
      lastAction: "—",
      compose: "infra",
      composeService: "coredns",
      noShell: true,
      created: "2026-04-14",
      imageId: "sha256:91be40…",
      ports: [{ published: 53, target: 53, proto: "udp" }],
      networks: ["infra_default"],
      mounts: [{ type: "bind", src: "./Corefile", dest: "/Corefile", ro: true }],
      envNames: [],
      labels: { "com.docker.compose.project": "infra", "com.docker.compose.service": "coredns" }
    })
  ];

  /* ---- Swarm tasks (per service) -------------------------------------------
     Each task carries the observability fields tasks.md requires: id, slot,
     node, desired vs current state, error, exit code, image digest, container
     id when one exists, and timestamps. A task that failed *before* a container
     existed has containerId:null → Workload Detail opens task inspect, not
     Container Detail. */
  const tasks = {
    traefik: [
      {
        slot: "traefik.1",
        taskId: "z9d4f2a1",
        node: "castor",
        desired: "running",
        state: "running",
        since: "14m",
        digest: "sha256:e21097bb4…44a8",
        containerId: "traefik.1.x8d4f2"
      },
      {
        slot: "traefik.2",
        taskId: "k1m9c7b3",
        node: "pollux",
        desired: "running",
        state: "running",
        since: "14m",
        digest: "sha256:e21097bb4…44a8",
        containerId: "traefik.2.k1m9c7"
      }
    ],
    "redis-cache": [
      {
        slot: "redis-cache.1",
        taskId: "b3f0aa12",
        node: "helios",
        desired: "running",
        state: "failed",
        since: "2m",
        digest: "—",
        containerId: "redis-cache.1.b3f0aa",
        err: "exit 1 · OOMKilled",
        exitCode: 137
      }
    ],
    "api-gateway": [
      {
        slot: "api-gateway.1",
        taskId: "g1a7e3",
        node: "castor",
        desired: "running",
        state: "running",
        since: "9d",
        digest: "sha256:0a44ee19c…7b2c",
        containerId: "api-gateway.1.g1a7e3"
      },
      {
        slot: "api-gateway.2",
        taskId: "g2b8f4",
        node: "pollux",
        desired: "running",
        state: "starting",
        since: "38s",
        digest: "sha256:0a44ee19c…7b2c",
        containerId: "api-gateway.2.g2b8f4"
      },
      /* Failed before a container existed — scheduler rejected the task; opens task inspect. */
      {
        slot: "api-gateway.3",
        taskId: "g3c9a5",
        node: "pollux",
        desired: "running",
        state: "rejected",
        since: "—",
        digest: "sha256:0a44ee19c…7b2c",
        containerId: null,
        err: "no suitable node (scheduling constraints not satisfiable)"
      }
    ],
    payments: [
      {
        slot: "payments.1",
        taskId: "p1d2e3",
        node: "castor",
        desired: "running",
        state: "running",
        since: "5m",
        digest: "sha256:c2218bd55…8a01",
        containerId: "payments.1.p1d2e3"
      },
      {
        slot: "payments.2",
        taskId: "p2f4a6",
        node: "pollux",
        desired: "shutdown",
        state: "failed",
        since: "5m",
        digest: "sha256:b7790aa12…3f4d",
        containerId: "payments.2.p2f4a6",
        err: "exit 1 · migrations error",
        exitCode: 1
      }
    ],
    "internal-api": [
      {
        slot: "internal-api.1",
        taskId: "i1n2a3",
        node: "castor",
        desired: "running",
        state: "running",
        since: "6h",
        digest: "sha256:6612da09f…0c5e",
        containerId: "internal-api.1.i1n2a3"
      }
    ],
    vault: [
      {
        slot: "vault.1",
        taskId: "v1a2u3",
        node: "castor",
        desired: "running",
        state: "running",
        since: "21d",
        digest: "sha256:44e1c90bb…a3f0",
        containerId: "vault.1.v1a2u3"
      }
    ],
    "backup-runner": [
      {
        slot: "backup-runner.1",
        taskId: "b1k2u3",
        node: "castor",
        desired: "complete",
        state: "complete",
        since: "1h",
        digest: "sha256:3ab77c01e…9d22",
        containerId: "backup-runner.1.b1k2u3",
        exitCode: 0
      }
    ],
    postgres: [
      {
        slot: "postgres.1",
        taskId: "p9g1s2",
        node: "castor",
        desired: "running",
        state: "running",
        since: "20d",
        digest: "sha256:5f0d7c93b…aa10",
        containerId: "postgres.1.p9g1s2"
      }
    ],
    qbittorrent: [
      {
        slot: "qbittorrent.1",
        taskId: "q8b3t7",
        node: "castor",
        desired: "running",
        state: "running",
        since: "12d",
        digest: "sha256:9f2a1c7b4e…e4a0",
        containerId: "qbittorrent.1.q8b3t7"
      }
    ]
  };

  /* ---- Containers — instance-scoped, the escape hatch behind Workloads -------
     mk() applies the full Container-Detail field set (containers.md § Required
     Information) so every container resolves to a complete detail page; values
     unknown from the Docker API are left as "—" rather than invented. */
  const mk = (o) => Object.assign({
    health: null, restartCount: 0, exitCode: null, desiredState: "running", taskErr: null,
    taskId: null, slot: null, created: "—", started: "—", finished: null,
    imageId: "—", repoDigests: [], platform: "linux/amd64",
    networks: [], exposedPorts: [], publishedPorts: [], mounts: [],
    entrypoint: "—", command: "—", workdir: "/",
    cpuLimit: "—", memLimit: "—", cpuReservation: "—", memReservation: "—",
    labels: {}, envNames: [], logDriver: "json-file", logsAvailable: true, noShell: false,
    composeProject: null, composeService: null, engine: "27.3"
  }, o);

  const containers = [
    mk({
      id: "traefik.1.x8d4f2",
      name: "traefik.1.x8d4f2",
      shortId: "9f2a1c7b4e8d",
      fullId: "9f2a1c7b4e8d3c1a77de9c2a1b8e44a8e21097bb4f0d7c93baa105f0d7c93b",
      workload: "traefik",
      owner: "Swarm service",
      node: "castor",
      state: "running",
      health: "healthy",
      image: "dhi.io/traefik:3",
      since: "14m",
      taskId: "z9d4f2a1",
      slot: "traefik.1",
      restartCount: 0,
      created: "2026-06-03 13:50:02",
      started: "2026-06-03 13:50:05",
      imageId: "sha256:a91e7c…",
      repoDigests: ["dhi.io/traefik@sha256:e21097bb4…44a8"],
      platform: "linux/amd64",
      networks: [{ name: "ingress", ip: "10.0.9.4" }, { name: "edge_proxy", ip: "172.18.0.4" }],
      exposedPorts: ["80/tcp", "443/tcp", "8080/tcp"],
      publishedPorts: [{ published: 80, target: 80, proto: "tcp" }, { published: 443, target: 443, proto: "tcp" }],
      mounts: [{ type: "bind", src: "/var/run/docker.sock", dest: "/var/run/docker.sock", ro: true }, {
        type: "volume",
        src: "traefik_acme",
        dest: "/acme",
        ro: false
      }],
      entrypoint: "/entrypoint.sh",
      command: "traefik --configFile=/etc/traefik/traefik.yml",
      workdir: "/",
      cpuLimit: "1.0",
      memLimit: "256 MiB",
      cpuReservation: "0.25",
      memReservation: "64 MiB",
      envNames: ["TRAEFIK_API_DASHBOARD", "TRAEFIK_LOG_LEVEL", "CF_DNS_API_TOKEN"],
      labels: { "com.docker.stack.namespace": "edge", "com.docker.swarm.service.name": "traefik", "com.docker.swarm.task.id": "z9d4f2a1" }
    }),
    mk({
      id: "traefik.2.k1m9c7",
      name: "traefik.2.k1m9c7",
      shortId: "k1m9c7b3aa44",
      fullId: "k1m9c7b3aa4408e44a8e21097bb4f0d7c93baa105f0d7c93b9f2a1c7b4e8d3c1a77de",
      workload: "traefik",
      owner: "Swarm service",
      node: "pollux",
      state: "running",
      health: "healthy",
      image: "dhi.io/traefik:3",
      since: "14m",
      taskId: "k1m9c7b3",
      slot: "traefik.2",
      restartCount: 1,
      created: "2026-06-03 13:49:02",
      started: "2026-06-03 13:50:51",
      imageId: "sha256:a91e7c…",
      repoDigests: ["dhi.io/traefik@sha256:e21097bb4…44a8"],
      platform: "linux/amd64",
      networks: [{ name: "ingress", ip: "10.0.9.5" }, { name: "edge_proxy", ip: "172.18.0.5" }],
      exposedPorts: ["80/tcp", "443/tcp", "8080/tcp"],
      publishedPorts: [{ published: 80, target: 80, proto: "tcp" }, { published: 443, target: 443, proto: "tcp" }],
      mounts: [{ type: "bind", src: "/var/run/docker.sock", dest: "/var/run/docker.sock", ro: true }, {
        type: "volume",
        src: "traefik_acme",
        dest: "/acme",
        ro: false
      }],
      entrypoint: "/entrypoint.sh",
      command: "traefik --configFile=/etc/traefik/traefik.yml",
      workdir: "/",
      cpuLimit: "1.0",
      memLimit: "256 MiB",
      cpuReservation: "0.25",
      memReservation: "64 MiB",
      envNames: ["TRAEFIK_API_DASHBOARD", "TRAEFIK_LOG_LEVEL", "CF_DNS_API_TOKEN"],
      labels: { "com.docker.stack.namespace": "edge", "com.docker.swarm.service.name": "traefik", "com.docker.swarm.task.id": "k1m9c7b3" }
    }),
    mk({
      id: "prometheus-server.1",
      name: "monitoring-prometheus-1",
      shortId: "3d9b41c8e7a2",
      fullId: "3d9b41c8e7a25f0d7c93baa10aa105f0d7c93b9f2a1c7b4e8d3c1a77de9c2a1b8e44",
      workload: "prometheus",
      owner: "Compose service",
      node: "pollux",
      state: "running",
      health: "healthy",
      image: "prom/prometheus:v3",
      since: "3h",
      composeProject: "monitoring",
      composeService: "prometheus",
      restartCount: 0,
      created: "2026-06-03 11:02:14",
      started: "2026-06-03 11:02:16",
      imageId: "sha256:3d9b41…",
      repoDigests: ["prom/prometheus@sha256:5f0d7c93b…aa10"],
      networks: [{ name: "monitoring_default", ip: "172.20.0.2" }],
      exposedPorts: ["9090/tcp"],
      publishedPorts: [{ published: 9090, target: 9090, proto: "tcp" }],
      mounts: [{ type: "volume", src: "prom_data", dest: "/prometheus", ro: false }, {
        type: "bind",
        src: "./prometheus.yml",
        dest: "/etc/prometheus/prometheus.yml",
        ro: true
      }],
      entrypoint: "/bin/prometheus",
      command: "--config.file=/etc/prometheus/prometheus.yml",
      workdir: "/prometheus",
      cpuLimit: "—",
      memLimit: "1 GiB",
      envNames: ["TZ"],
      labels: {
        "com.docker.compose.project": "monitoring", "com.docker.compose.service": "prometheus",
        "runhold.group": "observability", "runhold.description": "Metrics store for the cluster dashboards"
      }
    }),
    mk({
      id: "jellyfin.1",
      name: "media-jellyfin-1",
      shortId: "b1d7e9f4c0a8",
      fullId: "b1d7e9f4c0a891fe7d10ba22c91fe7d10ba22c9f2a1c7b4e8d3c1a77de9c2a1b8e44a8",
      workload: "jellyfin",
      owner: "Compose service",
      node: "pollux",
      state: "running",
      health: "healthy",
      image: "jellyfin/jellyfin:10.9",
      since: "2d",
      composeProject: "media",
      composeService: "jellyfin",
      restartCount: 0,
      created: "2026-06-01 09:14:00",
      started: "2026-06-01 09:14:03",
      imageId: "sha256:b1d7e9…",
      repoDigests: ["jellyfin/jellyfin@sha256:7d10ba22c…91fe"],
      networks: [{ name: "media_default", ip: "172.19.0.3" }],
      exposedPorts: ["8096/tcp"],
      publishedPorts: [{ published: 8096, target: 8096, proto: "tcp" }],
      mounts: [{ type: "volume", src: "jellyfin_config", dest: "/config", ro: false }, { type: "bind", src: "/srv/media", dest: "/media", ro: true }],
      entrypoint: "/jellyfin/jellyfin",
      command: "—",
      workdir: "/",
      memLimit: "2 GiB",
      envNames: ["JELLYFIN_PublishedServerUrl"],
      labels: { "com.docker.compose.project": "media", "com.docker.compose.service": "jellyfin" }
    }),
    mk({
      id: "postgres.1.p9g1s2",
      name: "postgres.1.p9g1s2",
      shortId: "2e88af0d7c93",
      fullId: "2e88af0d7c93baa105f0d7c93b9f2a1c7b4e8d3c1a77de9c2a1b8e44a8e21097bb4f",
      workload: "postgres",
      owner: "Swarm service",
      node: "castor",
      state: "running",
      health: "healthy",
      image: "postgres:16.2",
      since: "20d",
      taskId: "p9g1s2",
      slot: "postgres.1",
      restartCount: 0,
      created: "2026-05-14 02:10:00",
      started: "2026-05-14 02:10:04",
      imageId: "sha256:2e88af…",
      repoDigests: ["postgres@sha256:5f0d7c93b…aa10"],
      networks: [{ name: "core_default", ip: "10.0.7.2" }],
      exposedPorts: ["5432/tcp"],
      publishedPorts: [],
      mounts: [{ type: "volume", src: "pg_data", dest: "/var/lib/postgresql/data", ro: false }],
      entrypoint: "docker-entrypoint.sh",
      command: "postgres",
      workdir: "/",
      memLimit: "1 GiB",
      envNames: ["POSTGRES_DB", "POSTGRES_USER", "POSTGRES_PASSWORD"],
      labels: { "com.docker.stack.namespace": "core", "com.docker.swarm.service.name": "postgres" }
    }),
    mk({
      id: "redis-cache.1.b3f0aa",
      name: "redis-cache.1.b3f0aa",
      shortId: "c4e8810ff2a3",
      fullId: "c4e8810ff2a31aa105f0d7c93b9f2a1c7b4e8d3c1a77de9c2a1b8e44a8e21097bb4f",
      workload: "redis-cache",
      owner: "Swarm service",
      node: "helios",
      state: "failed",
      health: null,
      image: "redis:7.2",
      since: "—",
      taskId: "b3f0aa12",
      slot: "redis-cache.1",
      desiredState: "running",
      restartCount: 4,
      exitCode: 137,
      oomKilled: true,
      taskErr: "task: non-zero exit (137) · OOMKilled",
      created: "2026-06-03 13:50:11",
      started: "2026-06-03 13:51:00",
      finished: "2026-06-03 14:00:11",
      imageId: "sha256:c4e881…",
      repoDigests: ["redis@sha256:c4e8810ff…2a31"],
      networks: [{ name: "core_default", ip: "10.0.7.9" }],
      exposedPorts: ["6379/tcp"],
      publishedPorts: [],
      mounts: [{ type: "volume", src: "redis_data", dest: "/data", ro: false }],
      entrypoint: "docker-entrypoint.sh",
      command: "redis-server --maxmemory 256mb",
      workdir: "/data",
      cpuLimit: "0.5",
      memLimit: "256 MiB",
      envNames: ["REDIS_MAXMEMORY"],
      labels: { "com.docker.stack.namespace": "core", "com.docker.swarm.service.name": "redis-cache" }
    }),
    mk({
      id: "rabbitmq.1",
      name: "messaging-rabbitmq-1",
      shortId: "5af0c2e70b8d",
      fullId: "5af0c2e70b8d42cc9f5e70b8d42cc9f5e70b8d9f2a1c7b4e8d3c1a77de9c2a1b8e44",
      workload: "rabbitmq",
      owner: "Compose service",
      node: "helios",
      state: "running",
      health: "stale",
      image: "rabbitmq:3.13-management",
      since: "—",
      composeProject: "messaging",
      composeService: "rabbitmq",
      restartCount: 0,
      created: "2026-05-28 18:00:00",
      started: "2026-05-28 18:00:09",
      imageId: "sha256:5af0c2…",
      repoDigests: ["rabbitmq@sha256:2cc9f5e70…b8d4"],
      networks: [{ name: "messaging_default", ip: "172.21.0.2" }],
      exposedPorts: ["5672/tcp", "15672/tcp"],
      publishedPorts: [{ published: 5672, target: 5672, proto: "tcp" }, { published: 15672, target: 15672, proto: "tcp" }],
      mounts: [{ type: "volume", src: "rabbit_data", dest: "/var/lib/rabbitmq", ro: false }],
      entrypoint: "docker-entrypoint.sh",
      command: "rabbitmq-server",
      workdir: "/",
      logDriver: "syslog",
      logsAvailable: false,
      envNames: ["RABBITMQ_DEFAULT_USER", "RABBITMQ_DEFAULT_PASS"],
      labels: { "com.docker.compose.project": "messaging", "com.docker.compose.service": "rabbitmq" }
    }),
    mk({
      id: "open-speed-test",
      name: "open-speed-test",
      shortId: "1c0ab771177d",
      fullId: "1c0ab771177de9c2a1b8e44a8e21097bb4f0d7c93baa105f0d7c93b9f2a1c7b4e8d3c",
      workload: "open-speed-test",
      owner: "Standalone container",
      node: "castor",
      state: "running",
      health: "healthy",
      image: "openspeedtest/latest",
      since: "9d",
      restartCount: 0,
      created: "2026-05-25 08:00:00",
      started: "2026-05-25 08:00:02",
      imageId: "sha256:1c0ab7…",
      repoDigests: ["openspeedtest@sha256:1c0ab7711…77de"],
      networks: [{ name: "bridge", ip: "172.17.0.6" }],
      exposedPorts: ["3000/tcp"],
      publishedPorts: [{ published: 3000, target: 3000, proto: "tcp" }],
      mounts: [],
      entrypoint: "/bin/sh",
      command: "-c /start.sh",
      workdir: "/",
      envNames: [],
      labels: {}
    }),

    /* Edge-case container fixtures */
    mk({
      id: "api-gateway.1.g1a7e3",
      name: "api-gateway.1.g1a7e3",
      shortId: "0a44ee19c7b2",
      fullId: "0a44ee19c7b2ce44a8e21097bb4f0d7c93baa105f0d7c93b9f2a1c7b4e8d3c1a77de9c",
      workload: "api-gateway",
      owner: "Swarm service",
      node: "castor",
      state: "running",
      health: "healthy",
      image: "ghcr.io/acme/gateway:1.8",
      since: "9d",
      taskId: "g1a7e3",
      slot: "api-gateway.1",
      restartCount: 0,
      created: "2026-05-25 10:00:00",
      started: "2026-05-25 10:00:03",
      imageId: "sha256:0a44ee…",
      repoDigests: ["ghcr.io/acme/gateway@sha256:0a44ee19c…7b2c"],
      networks: [{ name: "ingress", ip: "10.0.9.8" }, { name: "edge_proxy", ip: "172.18.0.8" }],
      exposedPorts: ["8088/tcp"],
      publishedPorts: [{ published: 8088, target: 8088, proto: "tcp" }],
      mounts: [{ type: "volume", src: "gw_cache", dest: "/var/cache/gw", ro: false }],
      entrypoint: "/gateway",
      command: "serve --config /etc/gw/config.yml",
      workdir: "/",
      cpuLimit: "2.0",
      memLimit: "512 MiB",
      envNames: ["GW_UPSTREAMS", "GW_LOG_FORMAT"],
      labels: { "com.docker.stack.namespace": "edge", "com.docker.swarm.service.name": "api-gateway" }
    }),
    mk({
      id: "api-gateway.2.g2b8f4",
      name: "api-gateway.2.g2b8f4",
      shortId: "0a44ee19c7b2",
      fullId: "0a44ee19c7b2ce44a8e21097bb4f0d7c93baa105f0d7c93b9f2a1c7b4e8d3c1a77df0",
      workload: "api-gateway",
      owner: "Swarm service",
      node: "pollux",
      state: "running",
      health: "starting",
      image: "ghcr.io/acme/gateway:1.8",
      since: "38s",
      taskId: "g2b8f4",
      slot: "api-gateway.2",
      desiredState: "running",
      restartCount: 0,
      created: "2026-06-03 14:04:20",
      started: "2026-06-03 14:04:22",
      imageId: "sha256:0a44ee…",
      repoDigests: ["ghcr.io/acme/gateway@sha256:0a44ee19c…7b2c"],
      networks: [{ name: "ingress", ip: "10.0.9.9" }, { name: "edge_proxy", ip: "172.18.0.9" }],
      exposedPorts: ["8088/tcp"],
      publishedPorts: [{ published: 8088, target: 8088, proto: "tcp" }],
      mounts: [{ type: "volume", src: "gw_cache", dest: "/var/cache/gw", ro: false }],
      entrypoint: "/gateway",
      command: "serve --config /etc/gw/config.yml",
      workdir: "/",
      cpuLimit: "2.0",
      memLimit: "512 MiB",
      envNames: ["GW_UPSTREAMS", "GW_LOG_FORMAT"],
      labels: { "com.docker.stack.namespace": "edge", "com.docker.swarm.service.name": "api-gateway" }
    }),
    mk({
      id: "payments.1.p1d2e3",
      name: "payments.1.p1d2e3",
      shortId: "c2218bd558a0",
      fullId: "c2218bd558a01e90fa1c7722bd3f4db7790aa123f4dc2218bd558a01e90fa1c7722bd",
      workload: "payments",
      owner: "Swarm service",
      node: "castor",
      state: "running",
      health: "healthy",
      image: "ghcr.io/acme/payments:4",
      since: "5m",
      taskId: "p1d2e3",
      slot: "payments.1",
      restartCount: 0,
      created: "2026-06-03 13:59:10",
      started: "2026-06-03 13:59:13",
      imageId: "sha256:c2218b…",
      repoDigests: ["ghcr.io/acme/payments@sha256:c2218bd55…8a01"],
      networks: [{ name: "core_default", ip: "10.0.7.20" }],
      exposedPorts: ["9100/tcp"],
      publishedPorts: [{ published: 9100, target: 9100, proto: "tcp" }],
      mounts: [],
      entrypoint: "/payments",
      command: "serve",
      workdir: "/",
      cpuLimit: "1.0",
      memLimit: "256 MiB",
      envNames: ["PAY_PROVIDER", "PAY_WEBHOOK_SECRET"],
      labels: { "com.docker.stack.namespace": "core", "com.docker.swarm.service.name": "payments" }
    }),
    mk({
      id: "payments.2.p2f4a6",
      name: "payments.2.p2f4a6",
      shortId: "b7790aa123f4",
      fullId: "b7790aa123f4dc2218bd558a01e90fa1c7722bdb7790aa123f4dc2218bd558a01e90fa",
      workload: "payments",
      owner: "Swarm service",
      node: "pollux",
      state: "failed",
      health: null,
      image: "ghcr.io/acme/payments:4",
      since: "—",
      taskId: "p2f4a6",
      slot: "payments.2",
      desiredState: "shutdown",
      restartCount: 2,
      exitCode: 1,
      taskErr: "task: non-zero exit (1) · migrations error",
      created: "2026-06-03 13:55:10",
      started: "2026-06-03 13:55:14",
      finished: "2026-06-03 13:56:02",
      imageId: "sha256:b7790a…",
      repoDigests: ["ghcr.io/acme/payments@sha256:b7790aa12…3f4d"],
      networks: [{ name: "core_default", ip: "10.0.7.21" }],
      exposedPorts: ["9100/tcp"],
      publishedPorts: [],
      mounts: [],
      entrypoint: "/payments",
      command: "serve",
      workdir: "/",
      cpuLimit: "1.0",
      memLimit: "256 MiB",
      envNames: ["PAY_PROVIDER", "PAY_WEBHOOK_SECRET"],
      labels: { "com.docker.stack.namespace": "core", "com.docker.swarm.service.name": "payments" }
    }),
    mk({
      id: "internal-api.1.i1n2a3",
      name: "internal-api.1.i1n2a3",
      shortId: "6612da09f0c5",
      fullId: "6612da09f0c5e6612da09f0c5e6612da09f0c5e9f2a1c7b4e8d3c1a77de9c2a1b8e44",
      workload: "internal-api",
      owner: "Swarm service",
      node: "castor",
      state: "running",
      health: "healthy",
      image: "ghcr.io/acme/internal-api:2.4",
      since: "6h",
      taskId: "i1n2a3",
      slot: "internal-api.1",
      restartCount: 0,
      created: "2026-06-03 08:00:00",
      started: "2026-06-03 08:00:04",
      imageId: "sha256:6612da…",
      repoDigests: ["ghcr.io/acme/internal-api@sha256:6612da09f…0c5e"],
      platform: "linux/arm64",
      networks: [{ name: "core_default", ip: "10.0.7.30" }],
      exposedPorts: ["8080/tcp"],
      publishedPorts: [],
      mounts: [],
      entrypoint: "/api",
      command: "serve",
      workdir: "/",
      cpuLimit: "1.0",
      memLimit: "256 MiB",
      envNames: ["API_BASE_URL"],
      labels: { "com.docker.stack.namespace": "core", "com.docker.swarm.service.name": "internal-api" }
    }),
    mk({
      id: "vault.1.v1a2u3",
      name: "vault.1.v1a2u3",
      shortId: "44e1c90bba3f",
      fullId: "44e1c90bba3f044e1c90bba3f044e1c90bba3f09f2a1c7b4e8d3c1a77de9c2a1b8e44a",
      workload: "vault",
      owner: "Swarm service",
      node: "castor",
      state: "running",
      health: "healthy",
      image: "hashicorp/vault@sha256:44e1c9…f0",
      since: "21d",
      taskId: "v1a2u3",
      slot: "vault.1",
      restartCount: 0,
      created: "2026-05-13 00:00:00",
      started: "2026-05-13 00:00:05",
      imageId: "sha256:44e1c9…",
      repoDigests: ["hashicorp/vault@sha256:44e1c90bb…a3f0"],
      networks: [{ name: "core_default", ip: "10.0.7.40" }],
      exposedPorts: ["8200/tcp"],
      publishedPorts: [{ published: 8200, target: 8200, proto: "tcp" }],
      mounts: [{ type: "volume", src: "vault_data", dest: "/vault/data", ro: false }],
      entrypoint: "/usr/local/bin/docker-entrypoint.sh",
      command: "vault server -config=/vault/config",
      workdir: "/",
      memLimit: "128 MiB",
      envNames: ["VAULT_ADDR"],
      labels: { "com.docker.stack.namespace": "core", "com.docker.swarm.service.name": "vault" }
    }),
    mk({
      id: "backup-runner.1.b1k2u3",
      name: "backup-runner.1.b1k2u3",
      shortId: "3ab77c01e9d2",
      fullId: "3ab77c01e9d223ab77c01e9d223ab77c01e9d229f2a1c7b4e8d3c1a77de9c2a1b8e44",
      workload: "backup-runner",
      owner: "Swarm service",
      node: "castor",
      state: "exited",
      health: null,
      image: "ghcr.io/acme/backup:2.1",
      since: "1h",
      taskId: "b1k2u3",
      slot: "backup-runner.1",
      desiredState: "complete",
      restartCount: 0,
      exitCode: 0,
      created: "2026-06-03 13:00:00",
      started: "2026-06-03 13:00:05",
      finished: "2026-06-03 13:04:41",
      imageId: "sha256:3ab77c…",
      repoDigests: ["ghcr.io/acme/backup@sha256:3ab77c01e…9d22"],
      networks: [{ name: "core_default", ip: "10.0.7.50" }],
      exposedPorts: [],
      publishedPorts: [],
      mounts: [{ type: "volume", src: "pg_data", dest: "/backup/pg", ro: true }],
      entrypoint: "/backup.sh",
      command: "--target s3://acme-backups",
      workdir: "/",
      envNames: ["BACKUP_TARGET", "BACKUP_RETENTION"],
      labels: { "com.docker.stack.namespace": "core", "com.docker.stack.job": "true" }
    }),
    mk({
      id: "coredns.1",
      name: "infra-coredns-1",
      shortId: "91be40dd27c0",
      fullId: "91be40dd27c0891be40dd27c0891be40dd27c089f2a1c7b4e8d3c1a77de9c2a1b8e44",
      workload: "coredns",
      owner: "Compose service",
      node: "rhea",
      state: "running",
      health: "healthy",
      image: "gcr.io/coredns/coredns:1.11",
      since: "26d",
      composeProject: "infra",
      composeService: "coredns",
      restartCount: 0,
      created: "2026-05-08 12:00:00",
      started: "2026-05-08 12:00:01",
      imageId: "sha256:91be40…",
      repoDigests: ["gcr.io/coredns/coredns@sha256:91be40dd2…7c08"],
      networks: [{ name: "infra_default", ip: "172.22.0.2" }],
      exposedPorts: ["53/udp", "53/tcp"],
      publishedPorts: [{ published: 53, target: 53, proto: "udp" }],
      mounts: [{ type: "bind", src: "./Corefile", dest: "/Corefile", ro: true }],
      entrypoint: "/coredns",
      command: "-conf /Corefile",
      workdir: "/",
      noShell: true,
      memLimit: "64 MiB",
      envNames: [],
      labels: { "com.docker.compose.project": "infra", "com.docker.compose.service": "coredns" }
    })
  ];

  /* ---- Resources — non-primary Docker objects, grouped per resources.md. */
  const resources = {
    networks: [
      { name: "ingress", driver: "overlay", scope: "swarm", attachable: false, internal: false, system: true },
      { name: "core_default", driver: "overlay", scope: "swarm", attachable: true, internal: false },
      { name: "media_default", driver: "bridge", scope: "local", attachable: true, internal: false },
      { name: "tmp_buildx", driver: "bridge", scope: "local", attachable: true, internal: false },
      /* Evidence-incomplete: this network lives on `helios`, whose agent is offline, so the
         consumer projection cannot establish either answer and must report unknown — never safe
         (resources.md, data-model.md). `evidence: "offline"` is what a real projection derives
         from the owning agent's state; here it is authored so the state has a fixture at all. */
      { name: "helios_default", driver: "bridge", scope: "local", attachable: true, internal: false, evidence: "offline", node: "helios" }
    ],
    volumes: [
      { name: "pg_data", driver: "local", mountpoint: "/var/lib/docker/volumes/pg_data/_data", lastUsed: "now", protected: true },
      { name: "jellyfin_config", driver: "local", mountpoint: "/var/lib/docker/volumes/jellyfin_config/_data", lastUsed: "now", protected: false },
      { name: "old_cache_2024", driver: "local", mountpoint: "/var/lib/docker/volumes/old_cache_2024/_data", lastUsed: "94d ago", protected: false },
      /* Protected AND unused — Remove is offered, and the protect label blocks INSIDE the preflight (resources.md). */
      { name: "pg_backup_2025", driver: "local", mountpoint: "/var/lib/docker/volumes/pg_backup_2025/_data", lastUsed: "212d ago", protected: true }
    ],
    configs: [
      { name: "traefik_static", created: "2026-05-22", labels: ["com.docker.stack.namespace=edge"] },
      { name: "gateway_routes", created: "2026-04-30", labels: ["com.docker.stack.namespace=edge"] },
      { name: "promtail_legacy", created: "2025-11-05", labels: [] }
    ],
    /* Every secret a workload declares has a row here, so the derived "Used by
       services" count and the consumers panel describe the same cluster the
       workload list does. `smtp_password` is declared by nothing on purpose — it
       is the unused, safe-to-remove case. */
    secrets: [
      { name: "pg_password", created: "2026-05-04", labels: ["com.docker.stack.namespace=core"] },
      { name: "cf_dns_token", created: "2026-05-04" },
      { name: "registry_token", created: "2026-05-04" },
      { name: "pay_webhook_secret", created: "2026-04-02" },
      { name: "vault_unseal_key", created: "2026-01-04" },
      { name: "smtp_password", created: "2026-05-04" }
    ],
    /* `running` is the digest the node actually runs (known locally, always
       present); `remote` is what the reference resolves to at the registry — it
       is absent when policy skips the check (pinned) or the check failed
       (registry auth). Splitting them is what makes an auth failure legible:
       running is known, remote is not. `checkedAgo` (minutes) is the sort key
       behind the human `lastChecked` string. */
    images: [
      {
        ref: "dhi.io/traefik:3", registry: "dhi.io", running: "sha256:e21097bb4…44a8", remote: "sha256:7c1d40a9f…b0e2",
        lastChecked: "4m ago", checkedAgo: 4, size: "184.0 MB", platform: "linux/amd64", update: "available",
        policy: "Auto-refresh", policySource: "config",
        release: { status: "none", runningTag: "3", candidates: [], policySource: "config" }
      },
      {
        ref: "redis:7.2", registry: "docker.io", running: "sha256:c4e8810ff…2a31", remote: "sha256:c4e8810ff…2a31",
        lastChecked: "4m ago", checkedAgo: 4, size: "41.0 MB", platform: "linux/amd64", update: "major", from: "7.2", to: "7.4",
        policy: "Auto-refresh", policySource: "default",
        release: {
          status: "major-available", runningTag: "7.2", latestMajor: "7.4",
          candidates: [{ tag: "7.4", kind: "major" }], policySource: "default"
        }
      },
      {
        ref: "postgres:16.2", registry: "docker.io", running: "sha256:5f0d7c93b…aa10", remote: "sha256:5f0d7c93b…aa10",
        lastChecked: "4m ago", checkedAgo: 4, size: "438.0 MB", platform: "linux/amd64", update: "major", from: "16.2", to: "17.0",
        policy: "Auto-refresh", policySource: "default",
        release: {
          status: "major-available", runningTag: "16.2", latestMajor: "17.0",
          candidates: [{ tag: "17.0", kind: "major" }], policySource: "default"
        }
      },
      {
        ref: "qbittorrent:5.1.4",
        registry: "docker.io",
        running: "sha256:9f2a1c7b4…e4a0",
        remote: "—",
        lastChecked: "not checked",
        checkedAgo: null,
        checkNote: "Pinned tag — policy skips the registry check. Re-check anyway to see what the tag resolves to.",
        size: "122.0 MB",
        platform: "linux/amd64",
        update: "pinned",
        policy: "Pinned",
        policySource: "default",
        release: {
          status: "minor-available", runningTag: "5.1.4", latestPatch: "5.1.5", latestMinor: "5.2.0",
          candidates: [{ tag: "5.2.0", kind: "minor" }, { tag: "5.1.5", kind: "patch" }], policySource: "default"
        }
      },
      /* Digests here MUST match the workload that declares the reference — the
         Images row and the workload forensics panel are the same fact. */
      {
        ref: "ghcr.io/acme/internal-api:2.4", registry: "ghcr.io/acme", running: "sha256:6612da09f…0c5e", remote: "—",
        lastChecked: "failed 6m ago", checkedAgo: 6, checkError: "401 — token expired for ghcr.io/acme",
        size: "96.0 MB", platform: "linux/arm64", update: "registry-auth",
        policy: "Auto-refresh", policySource: "default", failureClass: "auth",
        release: {
          status: "check-failed", runningTag: "2.4", candidates: [], policySource: "default",
          failureClass: "auth", failureDetail: "registry rejected the credential before the tag list could be read"
        }
      }
    ]
  };

  /* Event timeline — merges Docker events, task state changes, Runhold
     operations, notifications, and audit entries. `src` is the lane: a Runhold operation is an
     audit row, as the product's endpoint files it. */
  /* Timeline rows. text is what this kit renders, worded as the console's formatter writes the
     structured fields (action, outcome, actor, node); the audit-lane rows also carry the structured
     fields the product's own endpoint returns — action, summary, node, result and outcome — so
     demo mode exercises the same client-side formatter the Activity list uses rather than showing
     a sentence nothing produces. */
  const timeline = {
    traefik: [
      { t: "2026-06-03 13:47:51", kind: "ok", src: "task", text: "Rollback completed · 2 tasks healthy on previous spec" },
      { t: "2026-06-03 13:47:20", kind: "danger", src: "event", text: "Rollback started" },
      { t: "2026-06-03 13:47:02", kind: "danger", src: "task", text: "Task traefik.2 rejected on pollux · health check failed" },
      { t: "2026-06-03 13:46:40", kind: "warn", src: "event", text: "Update paused · max failure ratio exceeded" },
      { t: "2026-06-03 13:46:02", kind: "info", src: "audit", text: "Manual restart by roberto (rolling · 2 tasks)" },
      {
        t: "2026-06-03 13:45:58", kind: "ok", src: "audit", text: "service restart · rolling restart · roberto · castor",
        action: "service.restart", summary: "roberto", node: "castor", result: "success",
        outcome: { kind: "lifecycle", lifecycle: { op: "restart", objectKind: "service", mode: "rolling" } }
      }
    ],
    "redis-cache": [
      { t: "2026-06-03 14:00:11", kind: "danger", src: "task", text: "Task redis-cache.1 exited · OOMKilled" },
      { t: "2026-06-03 13:54:02", kind: "warn", src: "notify", text: "Agent on helios offline · state may be stale" }
    ],
    "api-gateway": [
      { t: "2026-06-03 14:00:33", kind: "info", src: "task", text: "Task api-gateway.2 starting on pollux" },
      { t: "2026-06-03 14:00:31", kind: "info", src: "event", text: "Service update started · order stop-first · parallelism 1" },
      { t: "2026-06-03 14:00:30", kind: "warn", src: "task", text: "Task api-gateway.3 rejected · no suitable node" },
      {
        t: "2026-06-03 14:00:29", kind: "ok", src: "audit",
        text: "service image digest refresh · no change · digest current · scheduler · castor",
        action: "service.image_digest_refresh", summary: "scheduler", node: "castor",
        result: "success", outcome: { kind: "digest", digest: { change: "unchanged" } }
      }
    ],
    payments: [
      { t: "2026-06-03 13:56:02", kind: "warn", src: "event", text: "Rollback paused · max failure ratio exceeded" },
      { t: "2026-06-03 13:55:48", kind: "danger", src: "task", text: "Task payments.2 failed on pollux · exit 1 · migrations error" },
      { t: "2026-06-03 13:55:10", kind: "info", src: "event", text: "Service update started" }
    ],
    "internal-api": [
      {
        /* The refusal case: the row shows the phrase, and the raw error is not repeated beside
           it — the backend leaves it out of summary once there is an outcome. */
        t: "2026-06-03 08:00:12", kind: "info", src: "audit",
        text: "refresh skipped · Refused before anything ran: registry authentication failed · scheduler · castor",
        action: "refresh.skipped", summary: "scheduler", node: "castor",
        result: "success",
        outcome: { kind: "reason", reason: { phase: "preflight", reason: "auth-failed" } }
      },
      { t: "2026-06-03 08:00:04", kind: "info", src: "task", text: "Task internal-api.1 running on castor" }
    ],
    "backup-runner": [
      { t: "2026-06-03 13:04:41", kind: "ok", src: "task", text: "Job task completed · exit 0 · 1.2 GB written" },
      { t: "2026-06-03 13:00:05", kind: "info", src: "event", text: "Job started · run-to-completion mode" }
    ]
  };

  /* Maintenance jobs — runtime-only scheduled actions, grouped per maintenance.md
     (digest-refresh / scan / prune).
       source   : "ui" — created and managed in Runhold (schedule editable, deletable)
                  "file" — declared in a config file; the file is the source of truth
                  and UI editing is disabled with a reason (maintenance.md § Schedule).
       history  : newest first; history[0] is the last run. Per-target results are
                  machine-truthful → monospace. Fixture coverage: a FAILED run
                  (registry auth), a PARTIALLY-SKIPPED run (pinned / monitor-only),
                  and an OFFLINE-AGENT target (helios). A run's summary is the four
                  counts its report carries — checked · refreshed · skipped · failed —
                  and an up-to-date target counts as skipped.
       dryRun   : the precomputed preflight — names the blast radius before anything
                  runs and never implies IaC will change.
       runToast : what a manual "Run now" reports on completion in this kit. */
  const maintenance = [
    {
      id: "image-check", category: "digest-refresh", name: "digest-refresh",
      schedule: "Daily · 02:00 UTC", cron: "0 2 * * *", scope: "All workloads", nodes: ["castor", "pollux", "rhea", "helios"],
      enabled: true, next: "in 12h", nextAt: "2026-06-04 02:00 UTC",
      source: "file", configKey: "maintenance.digest_refresh",
      /* The error is the image's own failed check: the console reads it off the Images record,
         so there is one string for the registry's answer. */
      registryAuth: {
        target: "internal-api", registry: "ghcr.io/acme",
        error: resources.images.find((im) => im.ref === "ghcr.io/acme/internal-api:2.4").checkError
      },
      history: [
        {
          at: "2026-06-03 02:00", trigger: "scheduled", outcome: "fail", duration: "0:47",
          summary: "42 checked · 2 refreshed · 39 skipped · 1 failed",
          detail: "registry auth failed for internal-api",
          targets: [
            { target: "traefik", node: "castor", result: "ok", detail: "refreshed sha256:8be4471aa…d9c2 → sha256:e21097bb4…44a8" },
            { target: "payments", node: "pollux", result: "ok", detail: "refreshed sha256:b7790aa12…3f4d → sha256:c2218bd55…8a01" },
            { target: "qbittorrent", node: "castor", result: "skip", detail: "skipped: pinned tag (5.1.4)" },
            { target: "open-speed-test", node: "castor", result: "skip", detail: "skipped: monitor-only" },
            { target: "internal-api", node: "castor", result: "fail", detail: "registry auth failed" },
            { target: "redis-cache", node: "helios", result: "skip", detail: "skipped: agent offline at run time" }
          ],
          more: "36 more targets · digest current · no change"
        },
        {
          at: "2026-06-02 02:00", trigger: "scheduled", outcome: "ok", duration: "0:42",
          summary: "42 checked · 1 refreshed · 41 skipped · 0 failed",
          detail: "partially skipped — pinned and monitor-only policies",
          targets: [
            { target: "traefik", node: "castor", result: "ok", detail: "refreshed sha256:31f09ca12…77b0 → sha256:8be4471aa…d9c2" },
            { target: "qbittorrent", node: "castor", result: "skip", detail: "skipped: pinned tag (5.1.4)" },
            { target: "open-speed-test", node: "castor", result: "skip", detail: "skipped: monitor-only" }
          ],
          more: "39 more targets · digest current · no change"
        },
        {
          at: "2026-06-01 02:00", trigger: "scheduled", outcome: "ok", duration: "0:40",
          summary: "42 checked · 0 refreshed · 42 skipped · 0 failed", detail: "no change",
          targets: [
            { target: "qbittorrent", node: "castor", result: "skip", detail: "skipped: pinned tag (5.1.4)" },
            { target: "open-speed-test", node: "castor", result: "skip", detail: "skipped: monitor-only" }
          ],
          more: "40 more targets · digest current · no change"
        },
        {
          at: "2026-05-31 14:05", trigger: "manual · roberto", outcome: "ok", duration: "0:09",
          summary: "1 checked · 1 refreshed · 0 skipped · 0 failed", detail: "scoped to traefik",
          targets: [
            { target: "traefik", node: "castor", result: "ok", detail: "refreshed sha256:8be4471aa…d9c2 → sha256:e21097bb4…44a8" }
          ]
        }
      ],
      dryRun: {
        summary: "Would refresh 2 workloads on castor and pollux · 2 skipped: pinned tag, monitor-only · 1 check failed: registry auth · 1 unreachable: helios.",
        wouldLabel: "Would refresh",
        rows: [
          { target: "traefik", node: "castor", result: "would", detail: "sha256:e21097bb4…44a8 → sha256:7af3320dd…11ac" },
          { target: "payments", node: "pollux", result: "would", detail: "sha256:c2218bd55…8a01 → sha256:e90fa1c77…22bd" },
          { target: "qbittorrent", node: "castor", result: "skip", detail: "skipped: pinned tag (5.1.4) — policy" },
          { target: "open-speed-test", node: "castor", result: "skip", detail: "skipped: monitor-only — policy" },
          { target: "internal-api", node: "castor", result: "fail", detail: "can’t check: 401 Unauthorized · registry token expired" },
          { target: "redis-cache", node: "helios", result: "warn", detail: "unreachable: agent offline · would be skipped" }
        ],
        more: "36 more targets · digest current · no change",
        notes: [
          "Same-reference digest refresh only — a refresh is never a version upgrade.",
          "Pinned and monitor-only workloads are skipped by policy.",
          "IaC will not be affected."
        ]
      },
      runToast: {
        kind: "warn", icon: "triangle-alert", sticky: true, title: "Digest refresh finished with problems",
        msg: "2 refreshed · <span class=\"mono\">internal-api</span> still fails registry auth · <span class=\"mono\">helios</span> skipped (agent offline)."
      }
    },

    {
      id: "image-scan", category: "scan", name: "image-scan",
      schedule: "Daily · 08:30 UTC", cron: "30 8 * * *", scope: "All workloads", nodes: ["castor", "pollux", "rhea", "helios"],
      enabled: true, next: "in 18h", nextAt: "2026-06-04 08:30 UTC",
      source: "file", configKey: "maintenance.image_scan",
      history: [
        {
          at: "2026-06-03 08:31", trigger: "scheduled", outcome: "warn", duration: "0:12",
          summary: "37 checked · 2 would refresh · 35 skipped · 0 failed",
          detail: "partial — helios unreachable; its workloads were skipped",
          targets: [
            { target: "traefik", node: "castor", result: "ok", detail: "newer digest published · reported only — a scan never acts" },
            { target: "qbittorrent", node: "castor", result: "ok", detail: "5.1.5 and 5.2.0 published · informational — adopt via IaC" },
            { target: "redis-cache", node: "helios", result: "warn", detail: "unreachable: agent offline" },
            { target: "rabbitmq", node: "helios", result: "warn", detail: "unreachable: agent offline" }
          ],
          more: "33 more targets · no change"
        },
        {
          at: "2026-06-02 08:30", trigger: "scheduled", outcome: "ok", duration: "0:11",
          summary: "42 checked · 0 would refresh · 42 skipped · 0 failed", detail: "no change (monitor-only)", targets: [],
          more: "42 targets · no change"
        }
      ],
      runToast: {
        kind: "ok", icon: "circle-check", title: "Scan complete",
        msg: "37 of 42 checked · nothing new since 08:31 · <span class=\"mono\">helios</span> still unreachable."
      }
    },

    {
      id: "prune", category: "prune", name: "prune",
      schedule: "Weekly · Sun 04:30 UTC", cron: "30 4 * * 0", scope: "All nodes", nodes: ["castor", "pollux", "rhea", "helios"],
      enabled: true, next: "in 4d", nextAt: "2026-06-07 04:30 UTC",
      source: "file", configKey: "maintenance.prune",
      policy: { until: "168h", volumes: false, allImages: false },
      history: [
        {
          at: "2026-06-03 04:30", age: "9h ago", trigger: "scheduled", outcome: "fail", duration: "0:18",
          summary: "1 checked · 0 pruned · 0 skipped · 1 failed", detail: "Docker daemon returned an I/O error",
          targets: [
            { target: "pollux", node: "pollux", result: "fail", detail: "prune failed: input/output error" }
          ]
        },
        {
          at: "2026-05-31 04:30", trigger: "scheduled", outcome: "ok", duration: "1:07",
          summary: "4 checked · 3 pruned · 0 skipped · 1 failed",
          detail: "helios skipped: agent offline",
          targets: [
            {
              target: "castor",
              node: "castor",
              result: "ok",
              detail: "reclaimed 1.12 GB · 7 stopped containers · 19 dangling images · 0.3 GB build cache"
            },
            { target: "pollux", node: "pollux", result: "ok", detail: "reclaimed 0.51 GB · 3 stopped containers · 8 dangling images" },
            { target: "rhea", node: "rhea", result: "ok", detail: "reclaimed 0.21 GB · 2 stopped containers · 4 dangling images" },
            { target: "helios", node: "helios", result: "warn", detail: "skipped: agent offline · last contact 2026-05-31 04:12" }
          ]
        },
        {
          at: "2026-05-24 04:30", trigger: "scheduled", outcome: "ok", duration: "0:58",
          summary: "4 checked · 4 pruned · 0 skipped · 0 failed", detail: "all nodes pruned",
          targets: [
            { target: "castor", node: "castor", result: "ok", detail: "reclaimed 0.46 GB · 4 stopped containers · 9 dangling images" },
            { target: "pollux", node: "pollux", result: "ok", detail: "reclaimed 0.31 GB · 3 stopped containers · 5 dangling images" },
            { target: "rhea", node: "rhea", result: "ok", detail: "reclaimed 0.15 GB · 2 stopped containers · 3 dangling images" },
            { target: "helios", node: "helios", result: "ok", detail: "reclaimed 0.0 GB · nothing to prune" }
          ]
        }
      ],
      dryRun: {
        summary: "Would delete 11 stopped containers, 34 dangling images, and 1.8 GB of build cache across castor, pollux, and rhea · ~11.1 GB reclaimable · helios skipped: agent offline.",
        wouldLabel: "Would delete",
        rows: [
          {
            target: "castor",
            node: "castor",
            result: "would",
            detail: "6 stopped containers (0.4 GB) · 21 dangling images (6.1 GB) · build cache 1.4 GB"
          },
          {
            target: "pollux",
            node: "pollux",
            result: "would",
            detail: "3 stopped containers (0.2 GB) · 8 dangling images (1.5 GB) · build cache 0.3 GB"
          },
          {
            target: "rhea",
            node: "rhea",
            result: "would",
            detail: "2 stopped containers (0.2 GB) · 5 dangling images (0.9 GB) · build cache 0.1 GB"
          },
          { target: "helios", node: "helios", result: "warn", detail: "unreachable: agent offline · would be skipped" }
        ],
        notes: [
          "Named volumes are excluded (volumes=false) and tagged images are kept (all_images=false).",
          "Running resources are never touched.",
          "Deletion is permanent for the runtime objects listed. IaC will not be affected."
        ]
      },
      runToast: {
        kind: "ok", icon: "circle-check", title: "Prune complete",
        msg: "Reclaimed <span class=\"mono\">9.3 GB</span> across 3 nodes · <span class=\"mono\">helios</span> skipped (agent offline)."
      }
    }
  ];

  /* Recent runs — cross-job execution history (maintenance.md § Recent runs).
     jobId links each row to its job detail; every run also has audit entries. detail is the
     summary line the console derives from the run's counts (runSummaryLine): the run list carries
     counts, not targets. */
  const maintenanceRuns = [
    {
      t: "2026-06-03 08:31",
      jobId: "image-scan",
      job: "image-scan",
      outcome: "warn",
      detail: "2 would refresh",
      duration: "0:12"
    },
    {
      t: "2026-06-03 02:00",
      jobId: "image-check",
      job: "digest-refresh",
      outcome: "fail",
      detail: "2 refreshed · 1 failed",
      duration: "0:47"
    },
    {
      t: "2026-06-02 08:30",
      jobId: "image-scan",
      job: "image-scan",
      outcome: "ok",
      detail: "42 skipped",
      duration: "0:11"
    },
    {
      t: "2026-06-02 02:00",
      jobId: "image-check",
      job: "digest-refresh",
      outcome: "ok",
      detail: "1 refreshed",
      duration: "0:42"
    },
    {
      t: "2026-05-31 04:30",
      jobId: "prune",
      job: "prune",
      outcome: "ok",
      detail: "3 pruned · 1 failed",
      duration: "1:07"
    }
  ];

  /* Activity (audit/event log). Every action here is one the product actually emits: the
     dispatched ones from internal/transport/wire/wire.go, plus the records the controller writes
     by itself (job.run, refresh.skipped, terminal.*). Every detail string is what the console's
     own formatter produces from the outcome beside it (web/src/lib/auditOutcome.ts), and every
     outcome is one the backend can actually write and audit.ParseOutcome accepts on read.

     Each row carries three things the earlier fixtures did not: targetType, because a target name
     alone cannot say whether "traefik" is a service or a container; result in the API's own
     vocabulary (success | failure | partial | indeterminate) rather than the ok/warn/fail/skip
     shorthand; and outcome, the structured record the Detail column is rendered from. detail is
     kept as the rendered string so this kit stays readable on its own. */
  const activity = [
    {
      t: "2026-06-03 14:01",
      rel: "4m ago",
      actor: "roberto",
      action: "service.image_digest_refresh",
      target: "traefik",
      targetType: "service",
      node: "castor",
      trigger: "manual",
      result: "success",
      outcome: {
        kind: "digest",
        digest: {
          change: "refreshed",
          from: "sha256:8be4d1b1a31cbb1bb9b34a4d1f8a8e3d2c0b9a87665544332211ffeeddccbbaa",
          to: "sha256:e2109b0d3c4a5f6e7d8c9b0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e"
        }
      },
      detail: "updated sha256:8be4d1b1a…bbaa → sha256:e2109b0d3…3d4e"
    },
    {
      t: "2026-06-03 14:00",
      rel: "5m ago",
      actor: "scheduler",
      action: "compose.image_digest_refresh",
      target: "media/jellyfin",
      targetType: "compose_service",
      node: "castor",
      trigger: "scheduled",
      result: "success",
      outcome: {
        kind: "digest",
        digest: {
          change: "refreshed",
          to: "sha256:aa17c4e6d5b8f9021324354657687980a1b2c3d4e5f60718293a4b5c6d7e8f90",
          instances: { total: 3, refreshed: 3, settled: 3 }
        }
      },
      detail: "updated to sha256:aa17c4e6d…8f90 · 3 of 3 instances refreshed"
    },
    {
      /* A refresh the controller never got an answer for. It is the one result an operator must
         not read past: the target stays blocked until someone acknowledges it. */
      t: "2026-06-03 13:56",
      rel: "9m ago",
      actor: "scheduler",
      action: "service.image_digest_refresh",
      target: "payments",
      targetType: "service",
      node: "pollux",
      trigger: "scheduled",
      result: "indeterminate",
      outcome: { kind: "error", error: { code: "timeout" } },
      detail: "timed out — outcome unknown"
    },
    {
      t: "2026-06-03 13:46",
      rel: "19m ago",
      actor: "roberto",
      action: "service.restart",
      target: "traefik",
      targetType: "service",
      node: "castor",
      trigger: "manual",
      result: "success",
      /* No task count: the honest one would have to come from the agent, and the controller
         does not have it. See STATUS.md's recorded gap. */
      outcome: {
        kind: "lifecycle",
        lifecycle: { op: "restart", objectKind: "service", mode: "rolling" }
      },
      detail: "rolling restart"
    },
    {
      t: "2026-06-03 13:04",
      rel: "1h ago",
      actor: "scheduler",
      action: "job.run",
      target: "digest-refresh",
      targetType: "job",
      node: "castor",
      trigger: "scheduled",
      result: "success",
      outcome: { kind: "run", run: { scanned: 12, updated: 2, skipped: 10, failed: 0 } },
      detail: "12 scanned · 2 updated · 10 skipped · 0 failed"
    },
    {
      t: "2026-06-03 11:20",
      rel: "2h ago",
      actor: "scheduler",
      action: "node.prune",
      target: "pollux",
      targetType: "node",
      node: "pollux",
      trigger: "scheduled",
      result: "success",
      outcome: {
        kind: "prune",
        prune: { reclaimedBytes: 1840000000, removed: 12, containers: 4, images: 8, protectedSkipped: 2 }
      },
      detail: "reclaimed 1.8 GB · 12 removed · 2 protected"
    },
    {
      t: "2026-06-03 10:58",
      rel: "3h ago",
      actor: "ada",
      action: "container.remove",
      target: "redis-cache.1.b3f0aa",
      targetType: "container",
      node: "helios",
      trigger: "manual",
      result: "success",
      outcome: {
        kind: "lifecycle",
        lifecycle: { op: "remove", objectKind: "container", priorState: "exited" }
      },
      detail: "removed stopped container"
    },
    {
      t: "2026-06-03 08:31",
      rel: "5h ago",
      actor: "scheduler",
      action: "refresh.skipped",
      target: "redis-cache",
      targetType: "service",
      node: "helios",
      trigger: "scheduled",
      result: "success",
      /* A skip is a decision the run carried out, so it is a success — the reason is the point.
         Recorded once per change, not once per scan tick. */
      outcome: { kind: "reason", reason: { phase: "preflight", reason: "agent-offline" } },
      detail: "Refused before anything ran: the node's agent is offline"
    },
    {
      t: "2026-06-03 08:00",
      rel: "6h ago",
      actor: "scheduler",
      action: "refresh.skipped",
      target: "internal-api",
      targetType: "service",
      node: "castor",
      trigger: "scheduled",
      result: "success",
      /* A registry that rejects the credential is a refusal, not a failed action: the refresh
         never ran, so the run records why it was skipped. The reason is the image-check state
         slug and nothing else — never the registry's own failure text, which is prose that can
         name a URL. */
      outcome: { kind: "reason", reason: { phase: "preflight", reason: "auth-failed" } },
      detail: "Refused before anything ran: registry authentication failed"
    },
    {
      /* The failure case: an action the agent ran and answered for, carrying the error code it
         reported. The container was gone by the time the restart reached the node. */
      t: "2026-06-03 07:12",
      rel: "6h ago",
      actor: "ada",
      action: "container.restart",
      target: "api-gateway.1.g1a7e3",
      targetType: "container",
      node: "castor",
      trigger: "manual",
      result: "failure",
      outcome: { kind: "error", error: { code: "not_found" } },
      detail: "failed: not_found"
    },
    {
      /* terminal.start records that the controller ACCEPTED the session. It is written before
         anything is dispatched, so it cannot say a shell was opened — an agent that refuses the
         start would still have produced this row. */
      t: "2026-06-03 03:30",
      rel: "10h ago",
      actor: "roberto",
      action: "terminal.start",
      target: "media-jellyfin-1",
      targetType: "container",
      node: "pollux",
      trigger: "manual",
      result: "success",
      outcome: { kind: "terminal", terminal: { event: "start", node: "pollux" } },
      detail: "session accepted on pollux"
    },
    {
      t: "2026-06-03 03:01",
      rel: "11h ago",
      actor: "scheduler",
      action: "refresh.skipped",
      target: "qbittorrent",
      targetType: "service",
      node: "castor",
      trigger: "scheduled",
      result: "success",
      /* Not "pinned": a digest-only pinned reference writes no skip row at all on the Swarm
         path (ClassDigestOnlyPinned). Policy-blocked there means semver-pinned or monitor. */
      outcome: { kind: "reason", reason: { phase: "policy", reason: "semver-pinned" } },
      detail: "Skipped by policy: semver-pinned"
    },
    {
      t: "2026-06-03 03:00",
      rel: "11h ago",
      actor: "scheduler",
      action: "service.image_digest_refresh",
      target: "postgres",
      targetType: "service",
      node: "castor",
      trigger: "scheduled",
      result: "success",
      outcome: { kind: "digest", digest: { change: "unchanged" } },
      detail: "no change · digest current"
    }
  ];

  /* Two lines carry ANSI SGR escapes, as real application output does: the Logs
     tab renders their colour, and search and download see the text without them. */
  const logLines = [
    { t: "14:02:11.402", lvl: "info", msg: "172.18.0.4 - \"GET /healthz\" \u001b[32m200\u001b[0m 0.4ms" },
    { t: "14:02:11.118", lvl: "info", msg: "172.18.0.9 - \"POST /v1/jobs\" 202 12.8ms" },
    { t: "14:02:10.904", lvl: "warn", msg: "queue depth 1842 above soft limit 1500" },
    { t: "14:02:10.551", lvl: "info", msg: "claimed batch id=8841 size=64" },
    { t: "14:02:10.300", lvl: "info", msg: "172.18.0.4 - \"GET /metrics\" 200 1.1ms" },
    { t: "14:02:09.873", lvl: "error", msg: "upstream cache: \u001b[1;31mconnection refused\u001b[0m (redis:6379)" },
    { t: "14:02:09.402", lvl: "info", msg: "worker.2 heartbeat ok · lag 0.2s" },
    { t: "14:02:08.991", lvl: "info", msg: "claimed batch id=8840 size=64" }
  ];

  /* Shell candidates in PROBE ORDER — Terminal policy (file-defined, read at
     startup). The agent attaches the first one that exists; operators never
     pick from this list, they see what was found. */
  const shells = ["/bin/bash", "/bin/sh", "/busybox/sh"];

  /* ---- Consumers — ONE derivation, used by both the Resources tables and the
     resource panel. A resource's “used by” count and its consumers list can no
     longer disagree, because they are the same function. Consumers are read out
     of the declared workload specs (networks / volume mounts / configs /
     secrets / image reference), never authored a second time. */
  function consumersOf(kind, name) {
    const out = [];
    workloads.forEach((w) => {
      let how = null;
      if (kind === "network" && (w.networks || []).indexOf(name) >= 0) how = "attached";
      else if (kind === "volume") {
        const m = (w.mounts || []).find((x) => x.type === "volume" && x.src === name);
        if (m) how = "mounted at " + m.dest + (m.ro ? " · read-only" : " · read-write");
      } else if (kind === "config" && (w.configs || []).indexOf(name) >= 0) how = "config source";
      else if (kind === "secret" && (w.secrets || []).indexOf(name) >= 0) how = "secret source";
      else if (kind === "image" && w.image === name) how = "declared reference";
      if (how) out.push({ w: w, how: how });
    });
    return out;
  }

  /* Counts and removability are DERIVED from consumersOf, so “Used by”, “Safe to
     remove?”, the blocked Remove tooltip, and the panel always agree. Authored
     flags survive only where they encode something consumers can't express:
     `system` (predefined Docker networks are never removable) and `protected`
     (operator-marked, keeps data even at zero consumers). */
  [["network", resources.networks], ["volume", resources.volumes], ["config", resources.configs], ["secret", resources.secrets], ["image", resources.images]]
      .forEach(([kind, arr]) => arr.forEach((x) => {
        const n = consumersOf(kind, x.name || x.ref).length;
        /* Incomplete evidence answers "unknown" for BOTH the count and the verdict: a zero
           consumer count read off inventory that never arrived is not an observation of zero. */
        const decided = !x.evidence;
        x.usedBy = decided ? n : null;
        x.safety = decided ? (n === 0 && !x.system && !x.protected ? "safe" : "in-use") : "unknown";
        if (kind === "volume") {
          x.reclaim = decided && n === 0 && !x.protected;
          /* Unused but protect-labelled: removable only through the blocked preflight + admin override. */
          x.protectedRemovable = decided && n === 0 && !!x.protected;
        } else if (kind === "image") {
          /* The nested release answer lifted to a value the Release column can sort on. */
          x.releaseStatus = x.release ? x.release.status : "";
        } else {
          x.removable = decided && n === 0 && !x.system && !x.protected;
        }
      }));

  /* One job.run audit event per maintenance run, carrying the run's id, as the controller records
     it (internal/maintenance/runner_audit.go): the job's name is the target, and the jump opens the
     run report. The event has no outcome, so its detail is the console's fallback, target type and
     trigger. rel is floored against the dataset's 14:05 clock, as the console floors it. */
  const JOB_TARGET = { "image-check": "digest-refresh", "image-scan": "image-scan", prune: "prune" };
  const DATA_NOW = Date.parse("2026-06-03T14:05:00Z");
  const relOf = (t) => {
    const mins = Math.floor((DATA_NOW - Date.parse(t.replace(" ", "T") + ":00Z")) / 60000);
    if (mins < 1) return "now";
    if (mins < 60) return mins + "m ago";
    if (mins < 1440) return Math.floor(mins / 60) + "h ago";
    return Math.floor(mins / 1440) + "d ago";
  };
  const RUN_RESULT = { fail: "failure", warn: "partial" };
  maintenance.forEach((job) => job.history.forEach((run, i) => {
    const manual = run.trigger.startsWith("manual");
    activity.push({
      t: run.at,
      rel: relOf(run.at),
      actor: manual ? run.trigger.replace(/^manual\s*\S+\s*/i, "").trim() || "admin" : "scheduler",
      action: "job.run",
      target: JOB_TARGET[job.id],
      targetType: "job",
      trigger: manual ? "manual" : "schedule",
      result: RUN_RESULT[run.outcome] || "success",
      runId: job.id + ":" + i,
      detail: "job · " + (manual ? "manual" : "schedule")
    });
  }));
  // Newest first; a stable sort keeps a hand-written row ahead of a run row of the same minute.
  activity.sort((a, b) => b.t.localeCompare(a.t));

  return { nodes, agents, workloads, tasks, containers, resources, consumersOf, timeline, maintenance, maintenanceRuns, activity, logLines, shells };
})();
