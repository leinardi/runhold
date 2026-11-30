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

// Typed fixture factories: a complete literal base per API schema, with the fields a test cares
// about passed as overrides. The bases satisfy the generated types on their own, so a schema change
// that adds a required field fails here once instead of in every hand-written fixture.

import type { components } from '@/api/types.gen'

type Schemas = components['schemas']

const collectedAt = '2026-01-01T00:00:00Z'

export function makeAgent(overrides: Partial<Schemas['Agent']> = {}): Schemas['Agent'] {
  return {
    agentId: 'agent-1',
    displayName: 'node-1',
    hostname: 'node-1',
    os: 'linux',
    arch: 'amd64',
    engineVersion: '27.0.0',
    status: 'online',
    enrolledAt: collectedAt,
    ...overrides,
  }
}

export function makeNode(overrides: Partial<Schemas['Node']> = {}): Schemas['Node'] {
  return {
    nodeId: 'node-1',
    hostname: 'node-1',
    role: 'worker',
    availability: 'active',
    status: 'ready',
    engineVersion: '27.0.0',
    os: 'linux',
    arch: 'amd64',
    ...overrides,
  }
}

export function makeContainer(overrides: Partial<Schemas['Container']> = {}): Schemas['Container'] {
  return {
    containerId: 'ctr-1',
    name: 'app-1',
    agentId: 'agent-1',
    imageRef: 'nginx:latest',
    status: 'running',
    restartCount: 0,
    collectedAt,
    ...overrides,
  }
}

export function makeService(overrides: Partial<Schemas['Service']> = {}): Schemas['Service'] {
  return {
    serviceId: 'svc-1',
    name: 'app',
    imageRef: 'nginx:latest',
    mode: 'replicated',
    collectedAt,
    ...overrides,
  }
}

export function makeWorkload(overrides: Partial<Schemas['Workload']> = {}): Schemas['Workload'] {
  return {
    id: 'svc-1',
    type: 'swarm',
    name: 'app',
    status: 'running',
    imageRef: 'nginx:latest',
    imageState: 'uniform',
    flags: [],
    nodes: [],
    agentIds: [],
    stale: false,
    protected: false,
    ...overrides,
  }
}

export function makeNetwork(overrides: Partial<Schemas['Network']> = {}): Schemas['Network'] {
  return {
    networkId: 'net-1',
    name: 'app-net',
    driver: 'overlay',
    scope: 'swarm',
    usedBy: [],
    safeToRemove: 'safe',
    removalEligible: true,
    ...overrides,
  }
}

export function makeVolume(overrides: Partial<Schemas['Volume']> = {}): Schemas['Volume'] {
  return {
    volumeName: 'app-data',
    agentId: 'agent-1',
    driver: 'local',
    scope: 'local',
    usedBy: [],
    safeToRemove: 'safe',
    removalEligible: true,
    protected: false,
    reclaimCandidate: false,
    ...overrides,
  }
}

export function makeConfig(overrides: Partial<Schemas['SwarmConfig']> = {}): Schemas['SwarmConfig'] {
  return {
    configId: 'cfg-1',
    name: 'app-config',
    usedBy: [],
    safeToRemove: 'safe',
    removalEligible: true,
    ...overrides,
  }
}

export function makeSecret(overrides: Partial<Schemas['SwarmSecret']> = {}): Schemas['SwarmSecret'] {
  return {
    secretId: 'sec-1',
    name: 'app-secret',
    usedBy: [],
    safeToRemove: 'safe',
    removalEligible: true,
    ...overrides,
  }
}

export function makeJob(overrides: Partial<Schemas['Job']> = {}): Schemas['Job'] {
  return {
    name: 'digest-refresh',
    type: 'digest_refresh',
    source: 'file',
    configKey: 'maintenance.digest_refresh',
    enabled: true,
    schedule: '0 4 * * *',
    timezone: null,
    notifyOnFailure: false,
    scope: { swarmServices: { includeLabels: {}, excludeLabels: {} } },
    targetNodes: [],
    ...overrides,
  }
}

export function makeRun(overrides: Partial<Schemas['MaintenanceRun']> = {}): Schemas['MaintenanceRun'] {
  return {
    runId: 'run-1',
    jobName: 'digest-refresh',
    jobType: 'digest_refresh',
    trigger: 'manual',
    actor: 'admin',
    status: 'completed',
    dryRun: false,
    startedAt: collectedAt,
    ...overrides,
  }
}
