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

package config

const defaultConfigYAML = `
server:
  addr: ":8080"
  shutdown_timeout: 30
log:
  format: plain
  level: info
  include_time: true
db:
  path: runhold.db
auth:
  bootstrap_token: ""
image:
  update_policy: ""
  release_check: ""
  release_check_interval: 6h
  release_tag_hard_limit: 50000
agents:
  ping_interval: 30s
  ping_timeout: 10s
telemetry:
  disk:
    warn_used_percent: 85
    critical_used_percent: 95
    stale_after: 30m
  container:
    restart_recent_window: 15m
terminal:
  enabled: true
  default_shells: ["/bin/bash", "/bin/sh"]
  max_idle: 30m
  max_session_lifetime: 4h
  max_sessions: 32
  max_sessions_per_owner: 8
  max_sessions_per_agent: 8
  require_reauth: false
  record_metadata: false
maintenance:
  timezone: UTC
  digest_refresh:
    enabled: false
    schedule: "0 4 * * *"
    concurrency: 1
    dry_run: false
    targets:
      swarm_services:
        enabled: true
      compose_containers:
        enabled: false
    notify:
      on_success: false
      on_change: true
      on_failure: true
  image_scan:
    enabled: false
    schedule: "30 8 * * *"
    mode: monitor-only
    notify:
      on_success: false
      on_failure: true
    stale_after: 72h
  prune:
    enabled: false
    schedule: "30 4 * * 0"
    targets:
      nodes: all
    policy:
      until: 168h
      containers: true
      networks: true
      images: true
      build_cache: true
      all_images: false
      volumes: false
    concurrency_per_node: 1
    jitter: 5m
    dry_run: false
    notify:
      on_success: false
      on_reclaimed_space_over: 5GB
      on_failure: true
inventory:
  completeness_stale_after: 15m
resources:
  reclaim_candidate_after: 720h
events:
  retention: 168h
  prune_interval: 1h
tasks:
  retention: 168h
  prune_interval: 1h
service_update_history:
  retention: 168h
  prune_interval: 1h
metrics:
  prometheus:
    enabled: false
    path: /metrics
notifications:
  routes: []
  dedup_window: 15m
  flap_suppression_window: 5m
  history_retention: 720h
  history_prune_interval: 1h
  channels:
    email:
      enabled: false
    webhook:
      enabled: false
    gotify:
      enabled: false
    apprise:
      enabled: false
audit:
  sinks: []
`
