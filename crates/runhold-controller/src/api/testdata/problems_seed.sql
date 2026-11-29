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

-- The rows the problems body is answered over at 2026-11-18T10:00:00Z, one or more of every kind
-- (Go: zz_portgen_test.go in internal/api/problems).
INSERT INTO agents (agent_id, token_hash, hostname, display_name, os, arch, engine_version,
   swarm_role, status, enrolled_at, last_seen_at, offline_since, last_error, revoked_at) VALUES
 ('agent-off', 'h', 'worker-1', 'Kitchen NUC', 'linux', 'amd64', '27.0.0', 'worker', 'offline',
  '2026-11-01T00:00:00Z', '2026-11-18T09:39:30Z', '2026-11-18T09:40:00Z', NULL, NULL),
 ('agent-deg', 'h', 'worker-2', '', 'linux', 'amd64', '27.0.0', 'none', 'degraded',
  '2026-11-02T00:00:00Z', '2026-11-18T09:59:55Z', NULL,
  'Cannot connect to the Docker daemon at tcp://user:hunter2@host:2376.' || char(10) || char(9) || 'Is the docker daemon running?', NULL),
 ('agent-on', 'h', 'worker-3', '', 'linux', 'amd64', '27.0.0', 'worker', 'online',
  '2026-11-03T00:00:00Z', '2026-11-18T09:59:55Z', NULL, NULL, NULL),
 ('agent-std', 'h', 'standalone', '', 'linux', 'amd64', '27.0.0', 'none', 'online',
  '2026-11-04T00:00:00Z', '2026-11-18T09:59:55Z', NULL, NULL, NULL),
 ('agent-rev', 'h', 'worker-9', '', 'linux', 'amd64', '27.0.0', 'worker', 'offline',
  '2026-11-05T00:00:00Z', NULL, '2026-11-10T00:00:00Z', NULL, '2026-11-10T00:00:00Z');
INSERT INTO nodes (node_id, agent_id, hostname, role, availability, status, engine_version, os, arch,
   collected_at) VALUES
 ('node-off', 'agent-off', 'worker-1', 'worker', 'active', 'down', '27.0.0', 'linux', 'x86_64',
  '2026-11-18T09:39:00Z'),
 ('node-on', 'agent-on', 'worker-3', 'worker', 'active', 'ready', '27.0.0', 'linux', 'x86_64',
  '2026-11-18T09:59:00Z');
INSERT INTO agent_telemetry (agent_id, disk_available, docker_root_dir, disk_total_bytes,
   disk_used_bytes, collected_at) VALUES
 ('agent-on', 1, '/var/lib/docker', 1000, 965, '2026-11-18T09:58:00Z'),
 ('agent-std', 1, '', 1000, 900, '2026-11-18T09:58:00Z'),
 ('agent-off', 1, '/var/lib/docker', 1000, 990, '2026-11-18T09:38:00Z');
INSERT INTO services (service_id, agent_id, name, mode, replicas_desired, image_ref, image_digest,
   labels, collected_at, update_state, update_started_at) VALUES
 ('svc-short', 'agent-on', 'api', 'replicated', 2, 'api:1', 'sha256:api1', NULL,
  '2026-11-18T09:59:00Z', NULL, NULL),
 ('svc-rb', 'agent-on', 'rolling', 'replicated', 1, 'rb:2', NULL, NULL, '2026-11-18T09:59:00Z',
  'rollback_paused', '2026-11-18T09:50:00+02:00'),
 ('svc-flaky', 'agent-on', 'flaky', 'replicated', 1, 'flaky:1', NULL, NULL,
  '2026-11-18T09:59:00Z', NULL, NULL),
 ('svc-stale', 'agent-on', 'stale', 'replicated', 1, 'nginx:latest', 'sha256:old', NULL,
  '2026-11-18T09:59:00Z', NULL, NULL);
INSERT INTO tasks (task_id, service_id, node_id, agent_id, slot, image_ref, current_state,
   desired_state, error, collected_at, finished_at, version) VALUES
 ('t-short-1', 'svc-short', 'node-on', 'agent-on', 1, 'api:1', 'running', 'running', NULL,
  '2026-11-18T09:59:00Z', NULL, 1),
 ('t-short-2', 'svc-short', 'node-on', 'agent-on', 2, 'api:1', 'failed', 'shutdown',
  'no suitable node', '2026-11-18T09:59:00Z', '2026-11-18T09:55:00Z', 1),
 ('t-flaky-1', 'svc-flaky', 'node-on', 'agent-on', 1, 'flaky:1', 'running', 'running', NULL,
  '2026-11-18T09:59:00Z', NULL, 1),
 ('t-flaky-2', 'svc-flaky', 'node-on', 'agent-on', 1, 'flaky:1', 'failed', 'shutdown',
  'OOMKilled', '2026-11-18T09:59:00Z', '2026-11-18T09:50:00Z', 1),
 ('t-flaky-3', 'svc-flaky', 'node-off', 'agent-on', 1, 'flaky:1', 'rejected', 'shutdown', NULL,
  '2026-11-18T09:59:00Z', '2026-11-18T09:52:00.5Z', 1),
 ('t-stale-1', 'svc-stale', 'node-on', 'agent-on', 1, 'nginx:latest', 'running', 'running', NULL,
  '2026-11-18T09:59:00Z', NULL, 1);
INSERT INTO containers (container_id, agent_id, node_id, name, image_ref, status, health_status,
   restart_count, restart_count_changed_at, collected_at) VALUES
 ('c-sick', 'agent-on', 'node-on', 'web', 'web:1', 'running', 'unhealthy', 3,
  '2026-11-18T09:58:00Z', '2026-11-18T09:59:00Z'),
 ('c-loop', 'agent-on', 'node-on', 'worker', 'worker:1', 'restarting', NULL, 9, NULL,
  '2026-11-18T09:59:00Z'),
 ('c-bounce', 'agent-std', NULL, 'cron', 'cron:1', 'running', NULL, 4, '2026-11-18T09:55:00Z',
  '2026-11-18T09:59:00Z'),
 ('c-frozen', 'agent-off', 'node-off', 'frozen', 'frozen:1', 'running', 'unhealthy', 0, NULL,
  '2026-11-18T09:39:00Z');
-- failing_since postdates Go (QA-169): private:1 has failed since 09:30, and tool:2's onset is
-- unknown, so it has no since.
INSERT INTO image_checks (image_ref, platform, remote_digest, failure_class, failure_detail,
   last_check_at, last_success_at, anonymous, failing_since) VALUES
 ('nginx:latest', 'linux/amd64', 'sha256:new', NULL, NULL, 1794995880, 1794995880, 1, NULL),
 ('ghcr.io/org/private:1', 'linux/amd64', NULL, 'auth', 'unauthorized: authentication required',
  1794995820, NULL, 0, 1794994200),
 ('quay.io/org/tool:2', 'linux/amd64', NULL, 'tls', '', 1794995760, 1794988800, 1, NULL),
 ('nginx@sha256:aaaa', 'linux/amd64', NULL, 'digest_only_pinned', NULL, 1794995700, NULL, 1, NULL);
INSERT INTO image_update_history (id, target_type, target_id, target_name, image_ref, outcome,
   failure_class, failure_detail, actor, started_at) VALUES
 ('run-stale', 'service', 'svc-stale', 'stale', 'nginx:latest', 'timeout', 'timeout', 'deadline',
  'scheduler', 1794994200),
 ('run-stale-old', 'service', 'svc-stale', 'stale', 'nginx:latest', 'failed', 'tls', NULL,
  'scheduler', 1794988800),
 ('run-gone', 'service', 'svc-gone', 'gone', 'gone:1', 'failed', 'transport', NULL, 'scheduler',
  1794993600);
INSERT INTO ops_history (run_id, job_name, job_type, trigger, actor, status, dry_run, started_at,
   ended_at, summary_json) VALUES
 ('11111111-1111-4111-8111-111111111111', 'prune', 'prune', 'schedule', 'scheduler', 'partial',
  0, '2026-11-18T09:00:00Z', '2026-11-18T09:01:00Z', '{"scanned":3,"failed":1}'),
 ('22222222-2222-4222-8222-222222222222', 'digest-refresh', 'digest_refresh', 'schedule',
  'scheduler', 'failed', 0, '2026-11-18T09:00:00Z', '2026-11-18T09:01:00Z', NULL);
