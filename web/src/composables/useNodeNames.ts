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

import { computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { listNodes, nodeKeys, type Node } from '@/api/nodes'
import { listAgents, agentKeys } from '@/api/agents'

// useNodeNames resolves every known node id to the name an operator should read. One definition of
// the precedence, shared by the single-id lookup below and by any surface that must name a whole
// list of nodes at once (a node facet menu, say) — two copies of this rule could disagree about
// what the same host is called on two parts of the same page.
export function useNodeNames() {
  const { data: nodes } = useQuery({
    queryKey: nodeKeys.list(),
    queryFn: ({ signal }) => listNodes({}, signal),
  })

  // The operator-chosen name lives on the agent, not the node: a node is Swarm's record of a host,
  // an agent is Runhold's, and only the second one can be named.
  const { data: agents } = useQuery({
    queryKey: agentKeys.list(),
    queryFn: ({ signal }) => listAgents(signal),
  })

  // What an operator called this host wins over what the host calls itself — that is the whole
  // point of naming one. An agent that has never been named answers with its hostname, so this
  // is never a blank.
  const nameOf = computed(() => (id: string): string | null => {
    const agent = agents.value?.find((candidate) => candidate.nodeId === id)
    if (agent?.displayName) return agent.displayName

    const node = nodes.value?.find((n) => n.nodeId === id)
    return node?.hostname ?? null
  })

  // Every known node, named the same way, for surfaces that offer a node as a choice rather than
  // resolving one that is already known — a facet menu, say. Sorted by the label an operator
  // reads, not by the id they never see.
  const namedNodes = computed(() =>
    (nodes.value ?? [])
      .map((node) => ({
        id: node.nodeId,
        label: nameOf.value(node.nodeId) ?? node.nodeId.slice(0, 12),
      }))
      .sort((left, right) => left.label.localeCompare(right.label)),
  )

  return { nameOf, namedNodes }
}

/**
 * The hostname each node id names, in order, from a node list a surface has already loaded — the id
 * itself when the list does not know it. Unlike useNodeNames this reads the host's own name and never
 * an operator-chosen one, and it fetches nothing.
 */
export function hostnamesOf(nodes: readonly Node[], nodeIds: readonly string[]): string[] {
  const hostnameById = new Map(nodes.map((node) => [node.nodeId, node.hostname]))
  return nodeIds.map((id) => hostnameById.get(id) ?? id)
}
