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

export function inspectNodeData(id: string): Record<string, unknown> | undefined {
  const n = NODE_BY_ID.get(id)
  if (!n) return undefined
  const src = DL.nodes.find(x => nodeId(x.id) === id)
  return {
    ID: n.nodeId,
    Description: {
      Hostname: n.hostname,
      Resources: { NanoCPUs: 4_000_000_000, MemoryBytes: 8_589_934_592 },
      Engine: { EngineVersion: n.engineVersion },
    },
    Spec: { Role: n.role, Availability: 'active' },
    Status: { State: n.status, Addr: n.addr },
    ManagerStatus: n.role === 'manager'
      ? { Leader: src?.leader ?? false, Reachability: 'reachable' }
      : null,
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
