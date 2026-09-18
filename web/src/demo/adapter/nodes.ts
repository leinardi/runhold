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

import { DL } from '../dataset'
import { formatPruneResultDetail } from '@/lib/pruneFormat'
import { nodeId, type Agent, type Node, type PrunePolicy, type NodePrunePlan } from './mappers'
import { ALL_AGENTS, ALL_NODES, AGENT_BY_ID, NODE_BY_ID } from './indexes'
import { pruneResultForNode, toPrunePolicy, JOB_FIXTURE_BY_NAME } from './maintenance'

export function listAgentsData(): Agent[] {
  return ALL_AGENTS
}

export function getAgentData(id: string): Agent | undefined {
  return AGENT_BY_ID.get(id)
}

export function listNodesData(): Node[] {
  return ALL_NODES
}

export function getNodeData(id: string): Node | undefined {
  return NODE_BY_ID.get(id)
}

// The same shape a real agent answers node inspect with: an allow-listed projection of its own
// `docker info` (dockerclient.EngineInspect), decorated by the controller with a Runhold block that
// carries the bound agent's heartbeat. Proxies, SystemStatus and security options are never part of it.
export function inspectNodeData(id: string): Record<string, unknown> | undefined {
  const n = NODE_BY_ID.get(id)
  if (!n) return undefined
  const src = DL.nodes.find(x => nodeId(x.id) === id)
  const agent = n.agentId ? AGENT_BY_ID.get(n.agentId) : undefined
  const containers = src?.containers ?? 0
  const managers = DL.nodes.filter(x => x.role === 'manager').length

  return {
    ID: n.nodeId,
    Name: n.hostname,
    ServerVersion: n.engineVersion,
    OSType: n.os,
    OperatingSystem: 'Ubuntu 24.04 LTS',
    KernelVersion: '6.8.0-45-generic',
    Architecture: 'x86_64',
    NCPU: n.cpuCount,
    MemTotal: n.memBytes,
    Driver: 'overlay2',
    DriverStatus: [['Backing Filesystem', 'extfs'], ['Supports d_type', 'true']],
    DockerRootDir: '/var/lib/docker',
    Containers: containers,
    ContainersRunning: containers,
    ContainersPaused: 0,
    ContainersStopped: 0,
    Images: containers + 4,
    LoggingDriver: 'json-file',
    CgroupDriver: 'systemd',
    CgroupVersion: '2',
    DefaultRuntime: 'runc',
    Runtimes: ['io.containerd.runc.v2', 'runc'],
    Plugins: { Volume: ['local'], Network: ['bridge', 'host', 'overlay'], Authorization: [], Log: ['json-file', 'local'] },
    Labels: [],
    Swarm: {
      LocalNodeState: 'active',
      ControlAvailable: n.role === 'manager',
      NodeID: n.nodeId,
      NodeAddr: n.addr,
      Managers: managers,
      Nodes: DL.nodes.length,
    },
    Warnings: [],
    RegistryConfig: { IndexConfigs: ['docker.io'], Mirrors: [], InsecureRegistryCIDRs: ['127.0.0.0/8'] },
    Runhold: {
      agentStatus: n.agentStatus ?? 'unknown',
      lastSeenAt: agent?.lastSeenAt ?? null,
      leader: src?.leader ?? false,
      ...(n.agentStatus === 'online'
        ? {}
        : { note: 'the agent on this node is not online; this document is its last answer and may be stale' }),
    },
  }
}

// Node-scoped prune preview (POST /api/nodes/{id}/prune/plan) — the node detail page's "Prune
// preview" section. Reuses the prune job's fixture policy and the node's own `prune` fixture
// data, mirroring what internal/maintenance.Runner.PlanNodePrune computes for real.
export function nodePrunePlanData(id: string): NodePrunePlan | undefined {
  const src = DL.nodes.find(n => nodeId(n.id) === id)
  if (!src) return undefined

  const pruneFx = JOB_FIXTURE_BY_NAME.get('prune')
  const prunePolicy: PrunePolicy = pruneFx?.policy
    ? toPrunePolicy(pruneFx.policy)
    : { containers: true, networks: true, images: true, buildCache: true, allImages: false, volumes: false }

  if (src.agent === 'offline') {
    return {
      targetType: 'node', targetId: id, targetName: src.id,
      serviceId: id, service: src.id, node: id, image: '',
      result: 'failed', detail: 'agent offline', durationMs: 120,
      prunePolicy,
    }
  }

  const prune = pruneResultForNode(src.id)
  return {
    targetType: 'node', targetId: id, targetName: src.id,
    serviceId: id, service: src.id, node: id, image: '',
    result: 'would_prune', detail: formatPruneResultDetail(prune), durationMs: 180,
    prune,
    prunePolicy,
  }
}
