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

-- The rows the services read bodies are answered over (Go: zz_portgen_test.go in internal/api/services).
INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, status, enrolled_at) VALUES
 ('agent-1', 'h', 'alpha', 'linux', 'amd64', '27.0.0', 'online', '2026-11-01T00:00:00Z'),
 ('agent-2', 'h', 'gamma', 'linux', 'arm64', '27.0.0', 'offline', '2026-11-02T00:00:00Z');
INSERT INTO nodes (node_id, agent_id, hostname, role, availability, status, engine_version, os, arch) VALUES
 ('node-a', 'agent-1', 'alpha', 'manager', 'active', 'ready', '27.0.0', 'linux', 'x86_64'),
 ('node-b', 'agent-1', 'gamma', 'worker', 'active', 'down', '27.0.0', 'linux', 'aarch64'),
 ('node-c', 'agent-1', '', 'worker', 'active', 'ready', '27.0.0', 'linux', 'x86_64');
INSERT INTO services (service_id, agent_id, name, mode, replicas_desired, image_ref, image_digest, stack, ports,
   labels, collected_at, update_state, update_msg, update_started_at, update_completed_at, previous_image,
   created_at) VALUES
 ('svc-web', 'agent-1', 'web', 'replicated', 2, 'nginx:1.27', 'sha256:aaa', 'shop', '["30001:80/tcp"]',
  '{"runhold.managed":"true","runhold.group":"edge","runhold.description":"Front <door> & co"}',
  '2026-11-18T09:59:00Z', 'rollback_started', 'update paused due to failure', '2026-11-18T09:00:00Z', NULL,
  'nginx:1.26', '2026-11-01T10:00:00Z'),
 ('svc-api', 'agent-1', 'api', 'replicated', 1, 'ghcr.io/org/api:latest', NULL, 'shop', NULL,
  '{"runhold.declared-image":"ghcr.io/org/api:stable"}', '2026-11-18T09:59:00Z', NULL, NULL, NULL, NULL, NULL, NULL),
 ('svc-db', 'agent-1', 'db', 'replicated', 1, 'postgres:16.2', 'sha256:ddd', NULL, '[]',
  '{"runhold.managed":"true","runhold.release-check":"off"}', '2026-11-18T09:59:00Z', NULL, NULL, NULL, NULL,
  NULL, NULL),
 ('svc-cache', 'agent-1', 'cache', 'global', NULL, 'redis:7', 'sha256:old', NULL, NULL, '{"tier":"a&b"}',
  '2026-11-18T09:59:00Z', 'completed', 'Update completed.', '2026-11-18T08:00:00Z', '2026-11-18T08:05:00Z',
  NULL, NULL),
 ('svc-pinned', 'agent-1', 'pinned', 'replicated', 1,
  'nginx@sha256:aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111', NULL, NULL, NULL, NULL,
  '2026-11-18T09:59:00Z', 'updating', NULL, '2026-11-18T09:30:00Z', NULL, NULL, NULL),
 ('svc-monitor', 'agent-1', 'monitor', 'replicated', 1, 'busybox:latest', 'sha256:bbb', NULL, NULL,
  '{"runhold.update":"monitor-only","runhold.managed":"true"}', '2026-11-18T09:59:00Z', 'rollback_completed',
  'update rolled back', NULL, '2026-11-18T07:00:00Z', NULL, NULL),
 ('svc-quiet', NULL, 'quiet', 'replicated', 0, 'alpine:3', NULL, NULL, NULL, NULL, '2026-11-18T09:59:00Z',
  NULL, NULL, NULL, NULL, NULL, NULL);
INSERT INTO tasks (task_id, service_id, node_id, agent_id, slot, image_ref, image_digest, current_state,
   desired_state, error, exit_code, container_id, collected_at, created_at, started_at, finished_at, version) VALUES
 ('t-1', 'svc-web', 'node-a', 'agent-1', 1, 'nginx:1.27', 'sha256:aaa', 'running', 'running', NULL, NULL, 'c-1',
  '2026-11-18T09:59:00Z', '2026-11-18T09:00:00Z', '2026-11-18T09:00:05Z', NULL, 5),
 ('t-2', 'svc-web', 'node-b', 'agent-1', 2, 'nginx:1.27', NULL, 'failed', 'running', 'task: non-zero exit (1) <boom> éééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééé tail', 1, NULL,
  '2026-11-18T09:59:00Z', '2026-11-18T09:01:00Z', '2026-11-18T09:01:05Z', '2026-11-18T09:02:00Z', 4),
 ('t-3', 'svc-web', 'node-c', 'agent-1', NULL, 'nginx:1.26', NULL, 'rejected', 'shutdown', 'no suitable node', NULL,
  NULL, '2026-11-18T09:59:00Z', '2026-11-18T08:00:00Z', NULL, '2026-11-18T08:10:00Z', 3),
 ('t-4', 'svc-web', 'node-c', 'agent-1', 3, 'nginx:1.26', NULL, 'failed', 'shutdown', '', 2, NULL,
  '2026-11-18T09:59:00Z', '2026-11-18T07:00:00Z', '2026-11-18T07:00:05Z', '2026-11-18T07:30:00Z', 3),
 ('t-5', 'svc-web', NULL, 'agent-1', 1, 'nginx:1.26', NULL, 'failed', 'shutdown', 'exit 3', 3, NULL,
  '2026-11-18T09:59:00Z', '2026-11-18T06:00:00Z', '2026-11-18T06:00:05Z', '2026-11-18T06:30:00Z', 2),
 ('t-6', 'svc-web', 'node-a', 'agent-1', 1, 'nginx:1.26', NULL, 'failed', 'shutdown', 'exit 4', 4, NULL,
  '2026-11-18T09:59:00Z', '2026-11-18T05:00:00Z', '2026-11-18T05:00:05Z', '2026-11-18T05:30:00Z', 2),
 ('t-7', 'svc-web', 'node-a', 'agent-1', 1, 'nginx:1.26', NULL, 'failed', 'shutdown', 'exit 5', 5, NULL,
  '2026-11-18T09:59:00Z', '2026-11-18T04:00:00Z', '2026-11-18T04:00:05Z', 'not-a-time', 1),
 ('t-8', 'svc-api', 'node-b', 'agent-1', 1, 'ghcr.io/org/api:latest', NULL, 'running', 'shutdown', NULL, NULL,
  NULL, '2026-11-18T09:59:00Z', NULL, '2026-11-18T09:10:00Z', NULL, 1),
 ('t-9', 'svc-api', 'node-a', 'agent-1', 1, 'ghcr.io/org/api:latest', NULL, 'running', 'running', NULL, NULL,
  NULL, '2026-11-18T09:59:00Z', NULL, '2026-11-18T09:11:00Z', NULL, 1),
 ('t-10', 'svc-cache', 'node-b', 'agent-1', NULL, 'redis:7', 'sha256:old', 'running', 'running', NULL, NULL,
  NULL, '2026-11-18T09:59:00Z', NULL, NULL, NULL, 1),
 ('t-11', NULL, NULL, NULL, NULL, 'redis:7', NULL, 'failed', 'shutdown', 'orphan', NULL, NULL,
  '2026-11-18T09:59:00Z', NULL, NULL, '2026-11-18T09:00:00Z', 1);
INSERT INTO image_checks (image_ref, platform, remote_digest, index_digest, failure_class, failure_detail,
   last_check_at, last_success_at, anonymous) VALUES
 ('ghcr.io/org/api:stable', 'linux/amd64', 'sha256:apiamd', NULL, NULL, NULL, 100, 100, 0),
 ('ghcr.io/org/api:stable', 'linux/arm64', NULL, NULL, 'no_credential', 'no credential configured for "ghcr.io"',
  100, NULL, 0),
 ('redis:7', 'linux/amd64', 'sha256:new', 'sha256:newindex', NULL, NULL, 200, 200, 1),
 ('busybox:latest', 'linux/amd64', 'sha256:bbb', NULL, NULL, NULL, 300, 300, 1),
 ('nginx:1.27', 'linux/amd64', 'sha256:aaa', NULL, NULL, NULL, 50, 40, 1),
 ('postgres:16.2', 'linux/amd64', '', NULL, '', NULL, 60, 60, 0);
INSERT INTO image_release_checks (image_ref, repository, running_tag, status, latest_patch, latest_minor,
   latest_major, candidates_json, checked_at, last_success_at, failure_class, failure_detail) VALUES
 ('nginx:1.27', 'docker.io/library/nginx', '1.27', 'major-available', '1.27.4', '1.29.0', '2.0.1',
  '[{"tag":"1.27.4","kind":"patch"},{"tag":"1.29.0","kind":"minor"},{"tag":"2.0.1","kind":"major"}]',
  1763460000, 1763460000, NULL, NULL),
 ('postgres:16.2', 'docker.io/library/postgres', '16.2', 'minor-available', NULL, '16.4', NULL,
  '[{"tag":"16.4","kind":"minor"}]', 1763460000, NULL, NULL, NULL),
 ('redis:7', 'docker.io/library/redis', '7', 'check-failed', NULL, NULL, NULL, 'not json', 1763460000,
  1763000000, 'transport', 'dial tcp: i/o timeout'),
 ('ghcr.io/org/api:stable', 'ghcr.io/org/api', 'stable', 'scheme-not-understood', NULL, NULL, NULL, '', 0, NULL,
  NULL, NULL);
INSERT INTO service_update_transitions (service_id, state, previous_state, message, occurred_at) VALUES
 ('svc-web', 'updating', '', 'update in progress', '2026-11-18T09:00:00.000000000Z'),
 ('svc-web', 'paused', 'updating', 'update paused due to failure or early termination of task t-2',
  '2026-11-18T09:02:00.000000000Z'),
 ('svc-web', '', 'paused', '', '2026-11-18T09:02:30.000000000Z'),
 ('svc-web', 'rollback_started', 'paused', 'Rollback started.', '2026-11-18T09:03:00.000000000Z'),
 ('svc-monitor', 'rollback_completed', 'rollback_started', 'update rolled back', '2026-11-18T07:00:00.500000000Z');
INSERT INTO audit_events (operation_id, trigger, actor, target_type, target_id, node_id, action, result,
   error_details, started_at, outcome) VALUES
 ('op-1', 'manual', 'roberto', 'service', 'svc-web', 'node-a', 'service.restart', 'success', NULL,
  '2026-11-18T09:03:00Z', NULL),
 ('op-2', 'manual', 'roberto', 'service', 'svc-web', 'node-z', 'service.restart', 'failure',
  'Cannot connect to the Docker daemon at tcp://user:secret@host:2376', '2026-11-18T09:04:00Z', NULL),
 ('op-3', 'api_token', 'ci', 'service', 'svc-web', NULL, 'service.restart', 'failure', 'context deadline exceeded',
  '2026-11-18T09:05:00Z', '{"kind":"error","error":{"code":"timeout"}}'),
 ('op-4', 'manual', 'roberto', 'service', 'svc-web', NULL, 'service.restart', 'indeterminate', NULL,
  '2026-11-18T09:01:30Z', '{"kind":"lifecycle","lifecycle":{"op":"restart","objectKind":"service","mode":"rolling"}}'),
 ('op-5', 'schedule', 'scheduler', 'service', 'svc-web', NULL, 'digest_refresh', 'partial', NULL,
  '2026-11-18T08:59:00Z', '"secret"'),
 ('op-6', 'manual', 'roberto', 'node', 'svc-web', NULL, 'node_drain', 'success', NULL, '2026-11-18T09:03:30Z', NULL);
INSERT INTO docker_events (agent_id, type, action, actor_id, actor_name, service_id, container_id, scope,
   attributes_json, occurred_at, received_at) VALUES
 ('agent-1', 'container', 'die', 'c-2', 'web.2.abc', 'svc-web', 'c-2', 'swarm', '{"exitCode":"137"}',
  '2026-11-18T09:01:50.000000000Z', '2026-11-18T09:01:51.000000000Z'),
 ('agent-2', 'container', 'health_status: unhealthy', 'c-1', 'web.1.def', 'svc-web', 'c-1', 'swarm', NULL,
  '2026-11-18T09:02:10.000000000Z', '2026-11-18T09:02:11.000000000Z'),
 ('agent-9', 'container', 'start', 'c-1', '', 'svc-web', 'c-1', 'swarm', '{"exitCode":""}',
  '2026-11-18T09:00:05.000000000Z', '2026-11-18T09:00:06.000000000Z'),
 ('agent-1', 'service', 'update', 'svc-web', 'web', 'svc-web', NULL, 'swarm', '{}',
  '2026-11-18T09:00:00.000000000Z', '2026-11-18T09:00:01.000000000Z');
INSERT INTO notification_dispatches (event, severity, target_type, target_id, channel, outcome, error_class,
   summary, dispatched_at) VALUES
 ('service.rolled_back', 'critical', 'service', 'svc-web', 'webhook', 'success', '', 'web rolled back',
  '2026-11-18T09:03:10.000000000Z'),
 ('service.update_failed', 'warning', 'service', 'svc-web', 'email', 'failure', 'timeout', 'web failed',
  '2026-11-18T09:03:20.000000000Z'),
 ('service.update_failed', 'info', 'service', 'svc-web', 'slack', 'failure', '', 'web failed',
  '2026-11-18T09:03:21.000000000Z'),
 ('agent.offline', 'warning', 'agent', 'svc-web', 'webhook', 'success', '', 'agent offline',
  '2026-11-18T09:03:25.000000000Z');
