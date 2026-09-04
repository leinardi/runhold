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

import { computed, toValue } from 'vue'
import type { MaybeRefOrGetter } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { listNodes, nodeKeys } from '@/api/nodes'
import { listAgents, agentKeys } from '@/api/agents'

export function useNodeHostname(
  nodeId: MaybeRefOrGetter<string | null | undefined>,
  fallback?: MaybeRefOrGetter<string | null | undefined>,
) {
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

  const hostname = computed<string | null>(() => {
    const id = toValue(nodeId)
    if (!id) return toValue(fallback) ?? null

    // What an operator called this host wins over what the host calls itself — that is the whole
    // point of naming one. An agent that has never been named answers with its hostname, so this
    // is never a blank.
    const agent = agents.value?.find((candidate) => candidate.nodeId === id)
    if (agent?.displayName) return agent.displayName

    const node = nodes.value?.find((n) => n.nodeId === id)
    return node?.hostname ?? toValue(fallback) ?? id.slice(0, 12)
  })

  return { hostname }
}
