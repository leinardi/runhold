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

-- The rows the workloads read bodies are answered over (Go: zz_portgen_test.go in internal/api/workloads).
INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, status, enrolled_at,
   protocol_version, compose_capability, compose_capability_session) VALUES
 ('agent-1', 'h', 'alpha', 'linux', 'amd64', '27.0.0', 'online', '2026-11-01T00:00:00Z', 99,
  '{"projects":[{"projectName":"media","refreshEligible":true,"invocation":{"plugin":"/usr/libexec/docker/cli-plugins/docker-compose","workingDir":"/srv/compose/media","configFiles":["compose.yaml"],"envFiles":["media.env"],"profiles":["web"]}},{"projectName":"shop","refreshEligible":false,"reason":"the pinned Compose plugin is not usable"}],"capabilityComplete":true,"credentialHosts":["index.docker.io"],"credentialsComplete":true}', 'session-1'),
 ('agent-2', 'h', 'gamma', 'linux', 'arm64', '27.0.0', 'offline', '2026-11-02T00:00:00Z', 99, NULL, NULL),
 ('agent-3', 'h', 'delta', 'linux', 'amd64', '27.0.0', 'online', '2026-11-03T00:00:00Z', 0, NULL, NULL),
 ('agent-4', 'h', 'omega', 'linux', 'amd64', '27.0.0', 'online', '2026-11-03T00:00:00Z', 99, 'not json', 'session-4');
INSERT INTO nodes (node_id, agent_id, hostname, role, availability, status, engine_version, os, arch) VALUES
 ('node-a', 'agent-1', 'alpha', 'manager', 'active', 'ready', '27.0.0', 'linux', 'x86_64'),
 ('node-b', 'agent-1', 'gamma', 'worker', 'active', 'down', '27.0.0', 'linux', 'aarch64'),
 ('node-c', 'agent-1', '', 'worker', 'active', 'ready', '27.0.0', 'linux', 'x86_64');
INSERT INTO services (service_id, agent_id, name, mode, replicas_desired, image_ref, image_digest, stack,
   labels, collected_at, update_state, created_at) VALUES
 ('svc-api', 'agent-1', 'edge_api', 'replicated', 2, 'api:1', 'sha256:api1', 'edge',
  '{"runhold.managed":"true","runhold.group":"core","runhold.description":"The API"}', '2026-11-18T09:59:00Z',
  NULL, '2026-04-02T09:30:00Z'),
 ('svc-job', 'agent-1', 'migrate', 'replicated-job', 1, 'migrate:2', NULL, 'edge', NULL, '2026-11-18T09:59:00Z',
  NULL, NULL),
 ('svc-gjob', 'agent-1', 'sweep', 'global-job', NULL, 'sweep:1', NULL, NULL, NULL, '2026-11-18T09:59:00Z', NULL, NULL),
 ('svc-global', 'agent-1', 'Agentd', 'global', 0, 'agentd:1', NULL, NULL, '{"runhold.prune.protect":"true"}',
  '2026-11-18T09:59:00Z', NULL, NULL),
 ('svc-zero', 'agent-1', 'zero', 'replicated', 0, 'zero:1', NULL, NULL, NULL, '2026-11-18T09:59:00Z', NULL, NULL),
 ('svc-paused', 'agent-1', 'paused', 'replicated', 2, 'nginx:1', NULL, 'edge', '{"runhold.group":"core"}',
  '2026-11-18T09:59:00Z', 'paused', NULL),
 ('svc-rb', 'agent-1', 'rolling', 'replicated', 1, 'ghcr.io/org/rb:2', NULL, NULL, NULL, '2026-11-18T09:59:00Z',
  'rollback_started', NULL),
 ('svc-pend', 'agent-1', 'pending', 'replicated', 2, 'pend:1', NULL, NULL, NULL, '2026-11-18T09:59:00Z', NULL, NULL),
 ('svc-fail', 'agent-1', 'failing', 'replicated', 1, 'fail:1', NULL, NULL, NULL, '2026-11-18T09:59:00Z', NULL, NULL),
 ('svc-mixed', 'agent-1', 'mixed', 'replicated', 2, 'mix:2', NULL, NULL, NULL, '2026-11-18T09:59:00Z', 'updating',
  NULL),
 ('svc-pinned', 'agent-1', 'pinned', 'replicated', 1,
  'nginx@sha256:aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111', NULL, NULL, NULL,
  '2026-11-18T09:59:00Z', NULL, NULL);
-- The daemon's completed count for each job's current run, which Go did not collect (QA-160).
UPDATE services SET completed_tasks = 1 WHERE service_id IN ('svc-job', 'svc-gjob');
INSERT INTO tasks (task_id, service_id, node_id, agent_id, slot, image_ref, image_digest, current_state,
   desired_state, error, container_id, collected_at, created_at, started_at, finished_at, version) VALUES
 ('t-api-1', 'svc-api', 'node-a', 'agent-1', 1, 'api:1', 'sha256:api1', 'running', 'running', NULL, 'c-api-1',
  '2026-11-18T09:59:00Z', '2026-11-18T09:00:00Z', NULL, NULL, 1),
 ('t-api-2', 'svc-api', 'node-c', 'agent-1', 2, 'api:1', 'sha256:api1', 'running', 'running', NULL, 'c-api-2',
  '2026-11-18T09:59:00Z', '2026-11-18T09:00:00Z', NULL, NULL, 1),
 ('t-api-old', 'svc-api', 'node-b', 'agent-1', 1, 'api:0', NULL, 'failed', 'shutdown', 'old', NULL,
  '2026-11-18T09:59:00Z', '2026-11-18T08:00:00Z', NULL, '2026-11-18T08:30:00Z', 1),
 ('t-job-1', 'svc-job', 'node-a', 'agent-1', NULL, 'migrate:2', NULL, 'failed', 'shutdown', 'exit 1', NULL,
  '2026-11-18T09:59:00Z', '2026-11-18T09:00:00Z', NULL, '2026-11-18T09:01:00Z', 1),
 ('t-job-2', 'svc-job', 'node-a', 'agent-1', NULL, 'migrate:2', NULL, 'complete', 'complete', NULL, NULL,
  '2026-11-18T09:59:00Z', '2026-11-18T09:05:00Z', NULL, '2026-11-18T09:06:00Z', 1),
 ('t-gjob-1', 'svc-gjob', 'node-a', 'agent-1', NULL, 'sweep:1', NULL, 'complete', 'complete', NULL, NULL,
  '2026-11-18T09:59:00Z', '2026-11-18T09:00:00Z', NULL, NULL, 1),
 ('t-gjob-2', 'svc-gjob', 'node-c', 'agent-1', NULL, 'sweep:1', NULL, 'running', 'complete', NULL, NULL,
  '2026-11-18T09:59:00Z', 'garbage', NULL, NULL, 1),
 ('t-gjob-3', 'svc-gjob', NULL, 'agent-1', NULL, 'sweep:1', NULL, 'pending', 'complete', NULL, NULL,
  '2026-11-18T09:59:00Z', NULL, NULL, NULL, 1),
 ('t-paused-1', 'svc-paused', 'node-a', 'agent-1', 1, 'nginx:1', NULL, 'failed', 'running', 'boom', NULL,
  '2026-11-18T09:59:00Z', NULL, NULL, NULL, 1),
 ('t-rb-1', 'svc-rb', 'node-b', 'agent-1', 1, 'ghcr.io/org/rb:2', NULL, 'running', 'running', NULL, NULL,
  '2026-11-18T09:59:00Z', NULL, NULL, NULL, 1),
 ('t-pend-1', 'svc-pend', NULL, 'agent-1', 1, 'pend:1', NULL, 'pending', 'running', NULL, NULL,
  '2026-11-18T09:59:00Z', NULL, NULL, NULL, 1),
 ('t-pend-2', 'svc-pend', NULL, 'agent-1', 2, 'pend:1', NULL, 'assigned', 'running', NULL, NULL,
  '2026-11-18T09:59:00Z', NULL, NULL, NULL, 1),
 ('t-fail-1', 'svc-fail', 'node-c', 'agent-1', 1, 'fail:1', NULL, 'rejected', 'shutdown', 'no such image', NULL,
  '2026-11-18T09:59:00Z', '2026-11-18T09:00:00Z', NULL, '2026-11-18T09:00:10Z', 1),
 ('t-fail-2', 'svc-fail', NULL, 'agent-1', 1, 'fail:1', NULL, 'pending', 'running', NULL, NULL,
  '2026-11-18T09:59:00Z', '2026-11-18T09:00:20Z', NULL, NULL, 1),
 ('t-mixed-1', 'svc-mixed', 'node-a', 'agent-1', 1, 'mix:1', 'sha256:m1', 'running', 'running', NULL, NULL,
  '2026-11-18T09:59:00Z', NULL, NULL, NULL, 1),
 ('t-mixed-2', 'svc-mixed', 'node-a', 'agent-1', 2, 'mix:2', 'sha256:m2', 'running', 'running', NULL, NULL,
  '2026-11-18T09:59:00Z', NULL, NULL, NULL, 1);
INSERT INTO containers (container_id, agent_id, node_id, name, image_ref, image_digest, status, health_status,
   labels, compose_project, compose_service, swarm_task_id, swarm_service_id, created_at, collected_at,
   platform_os, platform_arch, exit_code, oom_killed, error) VALUES
 ('c-api-1', 'agent-1', 'node-a', 'edge_api.1.x', 'api:1', NULL, 'running', 'unhealthy', NULL, NULL, NULL, 't-api-1',
  'svc-api', NULL, '2026-11-18T09:59:00Z', 'linux', 'amd64', NULL, 0, NULL),
 ('c-api-2', 'agent-1', 'node-c', 'edge_api.2.y', 'api:1', NULL, 'running', 'starting', NULL, NULL, NULL, 't-api-2',
  'svc-api', NULL, '2026-11-18T09:59:00Z', 'linux', 'amd64', NULL, 0, NULL),
 ('c-orphan-task', 'agent-1', 'node-a', 'x.1.z', 'api:1', NULL, 'exited', NULL, NULL, NULL, NULL, 't-gone', NULL,
  NULL, '2026-11-18T09:59:00Z', NULL, NULL, 0, 0, NULL),
 ('c-web-1', 'agent-1', 'node-a', 'media-web-1', 'nginx:1', 'docker.io/library/nginx@sha256:web', 'running',
  'healthy', '{"runhold.managed":"true","runhold.group":"media","com.docker.compose.project":"media"}', 'media',
  'web', NULL, NULL, '2026-11-10T00:00:00Z', '2026-11-18T09:59:00Z', 'linux', 'amd64', NULL, 0, NULL),
 ('c-web-2', 'agent-1', 'node-a', 'media-web-2', 'nginx:1', 'sha256:web', 'running', NULL,
  '{"runhold.managed":"true","runhold.group":"other"}', 'media', 'web', NULL, NULL, '2026-11-09T00:00:00Z',
  '2026-11-18T09:59:00Z', 'linux', 'amd64', NULL, 0, NULL),
 ('c-web-run', 'agent-1', 'node-a', 'media-web-run', 'nginx:1', NULL, 'running', NULL,
  '{"com.docker.compose.oneoff":"TRUE"}', 'media', 'web', NULL, NULL, NULL, '2026-11-18T09:59:00Z', NULL, NULL,
  NULL, 0, NULL),
 ('c-db-1', 'agent-1', 'node-a', 'media-db-1', 'postgres:16', NULL, 'exited', NULL, '{"runhold.prune.protect":"true"}',
  'media', 'db', NULL, NULL, NULL, '2026-11-18T09:59:00Z', 'linux', 'amd64', 143, 0, NULL),
 ('c-shop-1', 'agent-1', 'node-a', 'shop-api-1', 'shopapi:1', NULL, 'running', NULL, NULL, 'shop', 'api', NULL,
  NULL, NULL, '2026-11-18T09:59:00Z', 'linux', 'amd64', NULL, 0, NULL),
 ('c-shop-2', 'agent-1', 'node-a', 'shop-api-2', 'shopapi:2', NULL, 'restarting', NULL, NULL, 'shop', 'api', NULL,
  NULL, NULL, '2026-11-18T09:59:00Z', 'linux', 'arm64', NULL, 0, NULL),
 ('c-shop-web', 'agent-1', 'node-a', 'shop-web-1', 'nginx:1', 'sha256:web', 'running', NULL,
  '{"runhold.managed":"true"}', 'shop', 'web', NULL, NULL, NULL, '2026-11-18T09:59:00Z', 'linux', 'amd64', NULL, 0,
  NULL),
 ('c-gw-1', 'agent-2', NULL, 'media-web-1', 'nginx:1', NULL, 'paused', NULL, NULL, 'media', 'web', NULL, NULL,
  NULL, '2026-11-18T09:59:00Z', NULL, NULL, NULL, 0, NULL),
 ('c-solo', 'agent-3', NULL, 'Solo', 'redis:7', NULL, 'running', NULL, '{"runhold.prune.protect":"true"}', NULL,
  NULL, NULL, NULL, '2026-11-08T00:00:00Z', '2026-11-18T09:59:00Z', 'linux', 'amd64', NULL, 0, NULL),
 ('c-dead', 'agent-3', NULL, 'dead', 'redis:7', NULL, 'exited', NULL, NULL, NULL, NULL, NULL, NULL, NULL,
  '2026-11-18T09:59:00Z', NULL, NULL, 137, 1, NULL),
 ('c-created', 'agent-3', NULL, 'created', 'busybox:1', NULL, 'created', NULL, NULL, NULL, NULL, NULL, NULL, NULL,
  '2026-11-18T09:59:00Z', NULL, NULL, NULL, 0, 'no such file'),
 ('c-labelonly', 'agent-3', NULL, 'half', 'busybox:1', NULL, 'running', NULL, NULL, 'half', NULL, NULL, NULL, NULL,
  '2026-11-18T09:59:00Z', NULL, NULL, NULL, 0, NULL),
 ('c-omega', 'agent-4', NULL, 'omega-app-1', 'nginx:1', NULL, 'running', NULL, NULL, 'omega', 'app', NULL, NULL,
  NULL, '2026-11-18T09:59:00Z', 'linux', 'amd64', NULL, 0, NULL),
 ('c-bad-ref', 'agent-1', 'node-a', 'media-bad-1', 'UPPER/Case:1', NULL, 'running', NULL, NULL, 'media', 'bad',
  NULL, NULL, NULL, '2026-11-18T09:59:00Z', 'linux', 'amd64', NULL, 0, NULL);
INSERT INTO image_checks (image_ref, platform, remote_digest, index_digest, failure_class, failure_detail,
   last_check_at, last_success_at, anonymous) VALUES
 ('nginx:1', 'linux/amd64', 'sha256:web', NULL, NULL, NULL, 100, 100, 0),
 ('nginx:1', 'linux/arm64', 'sha256:other', NULL, NULL, NULL, 90, 90, 1),
 ('api:1', 'linux/amd64', 'sha256:api2', NULL, NULL, NULL, 100, 100, 0),
 ('redis:7', 'linux/amd64', NULL, NULL, 'auth', 'unauthorized', 100, NULL, 0),
 ('ghcr.io/org/rb:2', 'linux/amd64', NULL, NULL, 'no_credential', 'no credential configured for "ghcr.io"', 100,
  NULL, 0);
INSERT INTO image_release_checks (image_ref, repository, running_tag, status, latest_patch, latest_minor,
   latest_major, candidates_json, checked_at, last_success_at) VALUES
 ('nginx:1', 'docker.io/library/nginx', '1', 'minor-available', NULL, '1.29', NULL, '[{"tag":"1.29","kind":"minor"}]',
  1763460000, 1763460000),
 ('api:1', 'docker.io/library/api', '1', 'major-available', NULL, NULL, '2', '[{"tag":"2","kind":"major"}]',
  1763460000, 1763460000),
 ('postgres:16', 'docker.io/library/postgres', '16', 'none', NULL, NULL, NULL, '[]', 1763460000, 1763460000);
INSERT INTO audit_events (operation_id, trigger, actor, target_type, target_id, action, result, started_at) VALUES
 ('op-1', 'manual', 'alice', 'service', 'svc-api', 'service.restart', 'success', '2026-03-01T12:00:00Z'),
 ('op-2', 'manual', 'alice', 'container', 'c-api-1', 'container.restart', 'success', '2026-03-01T14:00:00Z'),
 ('op-3', 'manual', 'alice', 'container', 'c-web-2', 'container.restart', 'success', '2026-03-01T13:00:00Z'),
 ('op-4', 'manual', 'alice', 'container', 'c-solo', 'container.stop', 'success', '2026-03-01T11:00:00Z'),
 ('op-5', 'manual', 'alice', 'service', 'svc-zero', 'service.restart', 'success', '2026-03-01T10:00:00Z'),
 ('op-6', 'manual', 'alice', 'node', 'svc-pend', 'node.prune', 'success', '2026-03-02T10:00:00Z');
