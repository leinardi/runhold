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
import { agentKeys, listAgents } from '@/api/agents'

export function useOfflineAgents() {
  const { data } = useQuery({
    queryKey: agentKeys.list(),
    queryFn: ({ signal }) => listAgents(signal),
  })

  const offlineAgents = computed(() =>
    (data.value ?? []).filter((agent) => agent.status === 'offline'),
  )

  const degradedAgents = computed(() =>
    (data.value ?? []).filter((agent) => agent.status === 'degraded'),
  )

  const unhealthyAgents = computed(() => [
    ...offlineAgents.value,
    ...degradedAgents.value,
  ])

  return {
    offlineAgents,
    offlineAgentCount: computed(() => offlineAgents.value.length),
    degradedAgents,
    degradedAgentCount: computed(() => degradedAgents.value.length),
    unhealthyAgents,
    unhealthyAgentCount: computed(() => unhealthyAgents.value.length),
  }
}
