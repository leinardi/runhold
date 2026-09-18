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
import { containerId, toNode, toAgent, toService, toTask, toContainer, toNetwork, toVolume, toConfig, toSecret, type Agent, type Node, type Service, type Task, type Container, type Network, type Volume, type SwarmConfig, type SwarmSecret } from './mappers'

export const NODE_SLUGS = new Set(DL.nodes.map(n => n.id))

export const ALL_AGENTS: Agent[] = DL.agents.map(toAgent)
export const ALL_NODES: Node[] = DL.nodes.map(toNode)
// Swarm fixtures only. The dataset describes Compose and standalone apps as workloads too, but a
// controller's /api/services never contains them — they exist there as containers — and serving
// them here as services minted ids that link to a workload nothing can resolve.
export const ALL_SERVICES: Service[] = DL.workloads.filter(w => w.type === 'Swarm').map(toService)

export const ALL_TASKS: Task[] = Object.entries(DL.tasks).flatMap(([wid, tasks]) =>
  tasks.map(t => toTask(t, wid)),
)

export const ALL_CONTAINERS: Container[] = DL.containers.map(toContainer)
export const ALL_NETWORKS: Network[] = DL.resources.networks.map(toNetwork)
export const ALL_VOLUMES: Volume[] = DL.resources.volumes.map(toVolume)
export const ALL_CONFIGS: SwarmConfig[] = DL.resources.configs.map(toConfig)
export const ALL_SECRETS: SwarmSecret[] = DL.resources.secrets.map(toSecret)

// ID-keyed maps for single-item lookups
export const AGENT_BY_ID = new Map(ALL_AGENTS.map(a => [a.agentId, a]))
export const NODE_BY_ID = new Map(ALL_NODES.map(n => [n.nodeId, n]))
export const SERVICE_BY_ID = new Map(ALL_SERVICES.map(s => [s.serviceId, s]))
export const TASK_BY_ID = new Map(ALL_TASKS.map(t => [t.taskId, t]))
export const CONTAINER_BY_ID = new Map(ALL_CONTAINERS.map(c => [c.containerId, c]))

// Which fixture workload a container backs, by the container's own API id.
//
// Built from the dataset's explicit `workload` field rather than matched on names: a standalone
// container's name and the workload it backs are routinely different (`open-speed-test` backs
// `speedtest`), and a name match would silently drop that workload's image-policy state.
export const DL_WORKLOAD_BY_CONTAINER_ID = new Map(
  DL.containers.map(c => [containerId(c.id), DL.workloads.find(w => w.id === c.workload)]),
)
export const NETWORK_BY_ID = new Map(ALL_NETWORKS.map(n => [n.networkId, n]))
export const CONFIG_BY_ID = new Map(ALL_CONFIGS.map(c => [c.configId, c]))
export const SECRET_BY_ID = new Map(ALL_SECRETS.map(s => [s.secretId, s]))
