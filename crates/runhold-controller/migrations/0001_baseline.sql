-- This file is part of Runhold.
--
-- Copyright (c) 2026 Roberto Leinardi
--
-- Runhold is free software: you can redistribute it and/or modify
-- it under the terms of the GNU General Public License as published by
-- the Free Software Foundation, either version 3 of the License, or
-- (at your option) any later version.
--
-- Runhold is distributed in the hope that it will be useful,
-- but WITHOUT ANY WARRANTY; without even the implied warranty of
-- MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
-- GNU General Public License for more details.
--
-- You should have received a copy of the GNU General Public License
-- along with Runhold.  If not, see <http://www.gnu.org/licenses/>.

-- The schema of a database the Go controller migrated through goose's 044, as one statement per
-- object: tables in foreign-key order, then views, indexes and triggers. Generated from Go, never
-- hand-edited; testenv/fixtures/db/schema.json is the equivalence gate.

CREATE TABLE nodes (
    id               INTEGER PRIMARY KEY,
    node_id          TEXT    NOT NULL UNIQUE,
    agent_id         TEXT,
    hostname         TEXT    NOT NULL,
    role             TEXT    NOT NULL,
    availability     TEXT    NOT NULL,
    status           TEXT    NOT NULL,
    manager_status   TEXT,
    engine_version   TEXT    NOT NULL,
    os               TEXT    NOT NULL,
    arch             TEXT    NOT NULL,
    addr             TEXT,
    labels           TEXT,
    cpu_count        INTEGER,
    mem_bytes        INTEGER,
    last_seen_at     TEXT,
    last_prune_at    TEXT,
    last_prune_result TEXT
, collected_at TEXT NOT NULL DEFAULT '', version INTEGER NOT NULL DEFAULT 0, removed_at TEXT, membership_confirmed_at TEXT);

CREATE TABLE "agents" (
    agent_id       TEXT    PRIMARY KEY,
    token_hash     TEXT    NOT NULL,
    hostname       TEXT    NOT NULL,
    os             TEXT    NOT NULL,
    arch           TEXT    NOT NULL,
    engine_version TEXT    NOT NULL,
    swarm_role     TEXT    NOT NULL DEFAULT 'none' CHECK (swarm_role IN ('manager', 'worker', 'none')),
    status         TEXT    NOT NULL DEFAULT 'offline' CHECK (status IN ('online', 'degraded', 'offline')),
    enrolled_at    TEXT    NOT NULL,
    last_seen_at   TEXT,
    last_error     TEXT
, offline_since TEXT, protocol_version INTEGER NOT NULL DEFAULT 0, compose_cli_version TEXT, compose_capability TEXT, compose_capability_session TEXT, compose_capability_at TEXT, display_name TEXT NOT NULL DEFAULT '', agent_version TEXT NOT NULL DEFAULT '', revoked_at TEXT);

CREATE TABLE services (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    service_id     TEXT    NOT NULL UNIQUE,
    agent_id       TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    name           TEXT    NOT NULL,
    mode           TEXT    NOT NULL,
    replicas_desired INTEGER,
    replicas_running INTEGER,
    image_ref      TEXT    NOT NULL,
    image_digest   TEXT,
    stack          TEXT,
    ports          TEXT,
    labels         TEXT,
    spec_json      TEXT,
    collected_at   TEXT    NOT NULL
, declared_image_ref TEXT, update_state TEXT, update_msg TEXT, update_started_at TEXT, update_completed_at TEXT, previous_image TEXT, version INTEGER NOT NULL DEFAULT 0, network_refs_json TEXT, config_refs_json TEXT, secret_refs_json TEXT, created_at TEXT);

CREATE TABLE tasks (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id         TEXT    NOT NULL UNIQUE,
    service_id      TEXT    REFERENCES services(service_id) ON DELETE SET NULL,
    node_id         TEXT    REFERENCES nodes(node_id) ON DELETE SET NULL,
    agent_id        TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    slot            INTEGER,
    image_ref       TEXT    NOT NULL,
    image_digest    TEXT,
    current_state   TEXT    NOT NULL,
    desired_state   TEXT    NOT NULL,
    error           TEXT,
    exit_code       INTEGER,
    container_id    TEXT,
    collected_at    TEXT    NOT NULL
, created_at  TEXT, started_at  TEXT, finished_at TEXT, version INTEGER NOT NULL DEFAULT 0);

CREATE TABLE containers (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    container_id     TEXT    NOT NULL UNIQUE,
    agent_id         TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    node_id          TEXT    REFERENCES nodes(node_id) ON DELETE SET NULL,
    name             TEXT    NOT NULL,
    image_ref        TEXT    NOT NULL,
    image_id         TEXT,
    status           TEXT    NOT NULL,
    health_status    TEXT,
    restart_count    INTEGER NOT NULL DEFAULT 0,
    ports            TEXT,
    labels           TEXT,
    compose_project  TEXT,
    compose_service  TEXT,
    swarm_task_id    TEXT,
    swarm_service_id TEXT,
    created_at       TEXT,
    started_at       TEXT,
    finished_at      TEXT,
    collected_at     TEXT    NOT NULL
, image_digest TEXT, networks_json TEXT, mounts_json TEXT, platform_os TEXT, platform_arch TEXT, restart_count_changed_at TEXT, repo_digests_json TEXT, exit_code INTEGER, oom_killed INTEGER, error TEXT);

CREATE TABLE networks (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    network_id   TEXT    NOT NULL UNIQUE,
    agent_id     TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    name         TEXT    NOT NULL,
    driver       TEXT    NOT NULL,
    scope        TEXT    NOT NULL,
    ipam_json    TEXT,
    labels       TEXT,
    internal     INTEGER NOT NULL DEFAULT 0,
    attachable   INTEGER NOT NULL DEFAULT 0,
    ingress      INTEGER NOT NULL DEFAULT 0,
    collected_at TEXT    NOT NULL
);

CREATE TABLE volumes (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    volume_name  TEXT    NOT NULL,
    agent_id     TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    driver       TEXT    NOT NULL,
    scope        TEXT    NOT NULL,
    mountpoint   TEXT,
    labels       TEXT,
    options      TEXT,
    collected_at TEXT    NOT NULL, first_seen_at TEXT, last_seen_used_at TEXT,
    UNIQUE(volume_name, agent_id)
);

CREATE TABLE configs (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    config_id    TEXT    NOT NULL UNIQUE,
    agent_id     TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    name         TEXT    NOT NULL,
    labels       TEXT,
    created_at   TEXT,
    updated_at   TEXT,
    collected_at TEXT    NOT NULL
, version INTEGER NOT NULL DEFAULT 0);

CREATE TABLE secrets (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    secret_id    TEXT    NOT NULL UNIQUE,
    agent_id     TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    name         TEXT    NOT NULL,
    labels       TEXT,
    created_at   TEXT,
    updated_at   TEXT,
    collected_at TEXT    NOT NULL
, version INTEGER NOT NULL DEFAULT 0);

CREATE TABLE image_checks (
    image_ref       TEXT    NOT NULL,
    platform        TEXT    NOT NULL,
    remote_digest   TEXT,
    index_digest    TEXT,
    failure_class   TEXT,
    failure_detail  TEXT,
    last_check_at   INTEGER NOT NULL,
    last_success_at INTEGER, anonymous INTEGER NOT NULL DEFAULT 0, size_bytes INTEGER,
    PRIMARY KEY (image_ref, platform)
);

CREATE TABLE ops_history (
    id           INTEGER PRIMARY KEY,
    run_id       TEXT    NOT NULL UNIQUE,
    job_name     TEXT    NOT NULL,
    job_type     TEXT    NOT NULL CHECK (job_type IN ('digest_refresh', 'prune', 'scan')),
    trigger      TEXT    NOT NULL CHECK (trigger IN ('manual', 'schedule', 'api_token')),
    actor        TEXT    NOT NULL,
    status       TEXT    NOT NULL CHECK (status IN ('running', 'completed', 'failed', 'partial', 'skipped')),
    dry_run      INTEGER NOT NULL DEFAULT 0,
    started_at   TEXT    NOT NULL,
    ended_at     TEXT,
    summary_json TEXT,
    detail_json  TEXT
);

CREATE TABLE docker_events (
    id              INTEGER PRIMARY KEY,
    agent_id        TEXT    NOT NULL,
    type            TEXT    NOT NULL,
    action          TEXT    NOT NULL,
    actor_id        TEXT    NOT NULL,
    actor_name      TEXT    NOT NULL DEFAULT '',
    service_id      TEXT,
    container_id    TEXT,
    scope           TEXT    NOT NULL DEFAULT '',
    attributes_json TEXT,
    occurred_at     TEXT    NOT NULL,
    received_at     TEXT    NOT NULL
);

CREATE TABLE notification_dispatches (
    id            INTEGER PRIMARY KEY,
    event         TEXT NOT NULL,
    severity      TEXT NOT NULL,
    target_type   TEXT NOT NULL DEFAULT '',
    target_id     TEXT NOT NULL DEFAULT '',
    channel       TEXT NOT NULL,
    outcome       TEXT NOT NULL,
    error_class   TEXT NOT NULL DEFAULT '',
    summary       TEXT NOT NULL DEFAULT '',
    dispatched_at TEXT NOT NULL
);

CREATE TABLE service_update_transitions (
    id             INTEGER PRIMARY KEY,
    service_id     TEXT NOT NULL,
    state          TEXT NOT NULL,
    previous_state TEXT NOT NULL DEFAULT '',
    message        TEXT NOT NULL DEFAULT '',
    occurred_at    TEXT NOT NULL
);

CREATE TABLE resource_tombstones (
    kind         TEXT    NOT NULL,
    resource_id  TEXT    NOT NULL,
    version      INTEGER NOT NULL DEFAULT 0,
    collected_at TEXT    NOT NULL,
    PRIMARY KEY (kind, resource_id)
);

CREATE TABLE agent_node_bindings (
    agent_id    TEXT PRIMARY KEY REFERENCES agents (agent_id) ON DELETE CASCADE,
    state       TEXT NOT NULL CHECK (state IN ('unknown', 'non_swarm', 'swarm_node')),
    node_id     TEXT UNIQUE,
    session_id  TEXT NOT NULL,
    observed_at TEXT NOT NULL,
    CHECK ((state = 'swarm_node') = (node_id IS NOT NULL))
);

CREATE TABLE inventory_coverage (
    agent_id     TEXT NOT NULL REFERENCES agents (agent_id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (
        kind IN ('node', 'service', 'task', 'container', 'network', 'volume', 'config', 'secret')
    ),
    session_id   TEXT NOT NULL,
    generation   INTEGER NOT NULL,
    complete     INTEGER NOT NULL,
    collected_at TEXT NOT NULL,
    PRIMARY KEY (agent_id, kind)
);

CREATE TABLE "audit_events" (
    id            INTEGER PRIMARY KEY,
    operation_id  TEXT    NOT NULL UNIQUE,
    trigger       TEXT    NOT NULL CHECK (trigger IN ('manual', 'schedule', 'api_token')),
    actor         TEXT    NOT NULL,
    target_type   TEXT    NOT NULL CHECK (target_type IN (
        'service', 'container', 'node', 'agent', 'job', 'agent_token',
        'network', 'volume', 'config', 'secret', 'compose_service'
    )),
    target_id     TEXT    NOT NULL,
    target_name   TEXT,
    node_id       TEXT,
    action        TEXT    NOT NULL,
    prev_state    TEXT,
    result        TEXT    NOT NULL CHECK (result IN (
        'success', 'failure', 'partial', 'indeterminate'
    )),
    error_details TEXT,
    started_at    TEXT    NOT NULL,
    ended_at      TEXT,
    run_id        TEXT
, outcome TEXT);

CREATE TABLE action_intents (
    operation_id TEXT NOT NULL PRIMARY KEY,
    trigger      TEXT NOT NULL CHECK (trigger IN ('manual', 'schedule', 'api_token')),
    actor        TEXT NOT NULL,
    target_type  TEXT NOT NULL,
    target_id    TEXT NOT NULL,
    target_name  TEXT,
    node_id      TEXT,
    action       TEXT NOT NULL,
    prev_state   TEXT,
    run_id       TEXT,
    started_at   TEXT NOT NULL
);

CREATE TABLE action_quarantines (
    target_type  TEXT NOT NULL,
    target_id    TEXT NOT NULL,
    operation_id TEXT NOT NULL,
    reason       TEXT NOT NULL,
    created_at   TEXT NOT NULL,
    PRIMARY KEY (target_type, target_id)
);

CREATE TABLE compose_project_declarations (
    agent_id       TEXT NOT NULL REFERENCES agents (agent_id) ON DELETE CASCADE,
    project        TEXT NOT NULL,
    services       TEXT NOT NULL DEFAULT '[]',
    network_keys   TEXT NOT NULL DEFAULT '[]',
    volume_keys    TEXT NOT NULL DEFAULT '[]',
    collected_at   TEXT NOT NULL,
    session_id     TEXT NOT NULL DEFAULT '',
    generation     INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (agent_id, project)
) STRICT;

CREATE TABLE compose_declaration_coverage (
    agent_id          TEXT PRIMARY KEY REFERENCES agents (agent_id) ON DELETE CASCADE,
    session_id        TEXT NOT NULL,
    generation        INTEGER NOT NULL,
    complete          INTEGER NOT NULL DEFAULT 0,
    incomplete_reason TEXT,
    collected_at      TEXT NOT NULL,
    updated_at        TEXT NOT NULL
) STRICT;

CREATE TABLE "image_update_history" (
    id             TEXT    NOT NULL PRIMARY KEY,
    target_type    TEXT    NOT NULL CHECK (target_type IN ('service', 'compose_service')),
    target_id      TEXT    NOT NULL,
    target_name    TEXT,
    image_ref      TEXT    NOT NULL,
    old_digest     TEXT,
    new_digest     TEXT,
    outcome        TEXT    NOT NULL CHECK (outcome IN (
        'applied', 'skipped', 'failed', 'partial', 'timeout'
    )),
    failure_class  TEXT,
    failure_detail TEXT,
    actor          TEXT    NOT NULL,
    started_at     INTEGER NOT NULL,
    finished_at    INTEGER
);

CREATE TABLE image_tag_lists (
    repository      TEXT    NOT NULL PRIMARY KEY,
    tags_json       TEXT,
    fetched_at      INTEGER NOT NULL,
    last_success_at INTEGER,
    failure_class   TEXT,
    failure_detail  TEXT,
    next_attempt_at INTEGER
);

CREATE TABLE image_release_checks (
    image_ref            TEXT    NOT NULL PRIMARY KEY,
    repository           TEXT    NOT NULL,
    running_tag          TEXT    NOT NULL,
    status               TEXT    NOT NULL CHECK (status IN (
        'none',
        'patch-available',
        'minor-available',
        'major-available',
        'scheme-not-understood',
        'check-failed',
        'digest-pinned'
    )),
    latest_patch         TEXT,
    latest_minor         TEXT,
    latest_major         TEXT,
    candidates_json      TEXT    NOT NULL DEFAULT '[]',
    checked_at           INTEGER NOT NULL,
    last_success_at      INTEGER,
    failure_class        TEXT,
    failure_detail       TEXT,
    notified_major       TEXT,
    notified_minor_patch TEXT
);

CREATE TABLE registry_host_backoff (
    host            TEXT    NOT NULL,
    class           TEXT    NOT NULL CHECK (class IN ('manifests', 'tags')),
    attempt         INTEGER NOT NULL DEFAULT 0,
    next_attempt_at INTEGER NOT NULL,
    set_at          INTEGER NOT NULL,
    last_error      TEXT,
    updated_at      INTEGER NOT NULL,
    PRIMARY KEY (host, class)
);

CREATE TABLE agent_telemetry (
    agent_id                        TEXT PRIMARY KEY REFERENCES agents (agent_id) ON DELETE CASCADE,
    disk_available                  INTEGER NOT NULL CHECK (disk_available IN (0, 1)),
    docker_root_dir                 TEXT    NOT NULL DEFAULT '',
    disk_total_bytes                INTEGER,
    disk_used_bytes                 INTEGER,
    reclaimable_bytes               INTEGER,
    images_reclaimable_bytes        INTEGER,
    containers_reclaimable_bytes    INTEGER,
    volumes_reclaimable_bytes       INTEGER,
    build_cache_reclaimable_bytes   INTEGER,
    collected_at                    TEXT    NOT NULL
);

CREATE UNIQUE INDEX idx_nodes_node_id ON nodes(node_id);

CREATE INDEX idx_nodes_agent_id ON nodes(agent_id);

CREATE INDEX idx_services_agent_id    ON services(agent_id);

CREATE INDEX idx_services_collected_at ON services(collected_at);

CREATE INDEX idx_services_stack        ON services(stack);

CREATE INDEX idx_tasks_service_id    ON tasks(service_id);

CREATE INDEX idx_tasks_node_id       ON tasks(node_id);

CREATE INDEX idx_tasks_current_state ON tasks(current_state);

CREATE INDEX idx_tasks_collected_at  ON tasks(collected_at);

CREATE INDEX idx_containers_agent_id       ON containers(agent_id);

CREATE INDEX idx_containers_node_id        ON containers(node_id);

CREATE INDEX idx_containers_status         ON containers(status);

CREATE INDEX idx_containers_swarm_service  ON containers(swarm_service_id);

CREATE INDEX idx_containers_collected_at   ON containers(collected_at);

CREATE INDEX idx_networks_agent_id     ON networks(agent_id);

CREATE INDEX idx_networks_collected_at ON networks(collected_at);

CREATE INDEX idx_volumes_agent_id     ON volumes(agent_id);

CREATE INDEX idx_volumes_collected_at ON volumes(collected_at);

CREATE INDEX idx_configs_agent_id     ON configs(agent_id);

CREATE INDEX idx_configs_collected_at ON configs(collected_at);

CREATE INDEX idx_secrets_agent_id     ON secrets(agent_id);

CREATE INDEX idx_secrets_collected_at ON secrets(collected_at);

CREATE INDEX idx_agents_status ON agents (status);

CREATE INDEX idx_ops_history_started_at ON ops_history(started_at);

CREATE INDEX idx_ops_history_job_type   ON ops_history(job_type);

CREATE INDEX idx_ops_history_job_name    ON ops_history(job_name, started_at DESC);

CREATE INDEX idx_docker_events_occurred_at ON docker_events(occurred_at);

CREATE INDEX idx_docker_events_service     ON docker_events(service_id, occurred_at DESC);

CREATE INDEX idx_docker_events_container   ON docker_events(container_id, occurred_at DESC);

CREATE INDEX idx_tasks_service_transition
    ON tasks(service_id, COALESCE(finished_at, started_at, created_at) DESC, id DESC);

CREATE INDEX idx_notification_dispatches_dispatched_at
    ON notification_dispatches(dispatched_at);

CREATE INDEX idx_notification_dispatches_target
    ON notification_dispatches(target_type, target_id, dispatched_at DESC);

CREATE INDEX idx_service_update_transitions_service
    ON service_update_transitions(service_id, occurred_at DESC);

CREATE INDEX idx_service_update_transitions_occurred_at
    ON service_update_transitions(occurred_at);

CREATE UNIQUE INDEX idx_audit_events_operation_id ON audit_events (operation_id);

CREATE INDEX idx_audit_events_started_at   ON audit_events (started_at);

CREATE INDEX idx_audit_events_target       ON audit_events (target_type, target_id);

CREATE INDEX idx_audit_events_actor        ON audit_events (actor);

CREATE INDEX idx_audit_events_run_id       ON audit_events (run_id);

CREATE UNIQUE INDEX idx_action_intents_target ON action_intents (target_type, target_id);

CREATE INDEX idx_action_intents_started_at ON action_intents (started_at);

CREATE INDEX idx_compose_declarations_project ON compose_project_declarations (project);

CREATE INDEX idx_image_update_history_target
    ON image_update_history (target_type, target_id, started_at DESC);

CREATE INDEX idx_image_update_history_image
    ON image_update_history (image_ref, started_at DESC);

CREATE INDEX idx_image_release_checks_repository
    ON image_release_checks(repository);

CREATE UNIQUE INDEX idx_agents_hostname ON agents (hostname);
