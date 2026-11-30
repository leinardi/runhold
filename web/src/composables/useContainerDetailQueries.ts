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

import { computed, toValue, type MaybeRefOrGetter } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { containerKeys, getContainer } from '@/api/containers'
import { agentKeys, listAgents } from '@/api/agents'
import { getService, serviceKeys } from '@/api/services'
import { composeWorkloadId, standaloneWorkloadId, swarmWorkloadId } from '@/lib/workloadId'
import { ownerType } from '@/components/detail/ownerType'
import { isAgentUnreachable } from '@/composables/useAgentReachability'
import { isNotFoundError } from '@/api/errors'
import { isComposeOneOff } from '@/lib/composeOneOff'
import { containerStatus, hasContainerEnded, isLiveContainer } from '@/lib/containerStatus'

/**
 * What the container detail page reads before it decides anything: the container itself, the agent
 * that answers for it, and the workload that owns it.
 *
 * The agent's reachability lives here rather than beside the buttons because every gated action,
 * every letter shortcut and the signal stack must get the same answer, and the only way to
 * guarantee that is for there to be one. The sections fetch what they render themselves, through
 * the same query keys, so nothing is handed down a level purely to be displayed.
 */
export function useContainerDetailQueries(containerId: MaybeRefOrGetter<string>) {
  const id = computed(() => toValue(containerId))

  const { data: container, isPending, isError: containerErrored, error: containerError } = useQuery({
    queryKey: computed(() => containerKeys.detail(id.value)),
    queryFn: ({ signal }) => getContainer(id.value, signal),
  })

  const { data: agentsData, isPending: agentsPending } = useQuery({
    queryKey: agentKeys.list(),
    queryFn: ({ signal }) => listAgents(signal),
  })

  const parentServiceId = computed(() => container.value?.serviceId ?? null)

  const { data: parentService } = useQuery({
    queryKey: computed(() => (parentServiceId.value ? serviceKeys.detail(parentServiceId.value) : ['noop'])),
    queryFn: ({ signal }) => (parentServiceId.value
      ? getService(parentServiceId.value, signal)
      : Promise.resolve(null)),
    enabled: computed(() => !!parentServiceId.value),
  })

  const agents = computed(() => agentsData.value ?? [])

  const containerAgent = computed(() =>
    container.value ? agents.value.find(a => a.agentId === container.value!.agentId) : undefined,
  )

  const agentStatus = computed(() => {
    if (agentsPending.value) return 'unknown' as const
    const status = containerAgent.value?.status
    if (status === 'online' || status === 'degraded' || status === 'offline') return status

    return 'unknown' as const
  })

  const isOffline = computed(() => isAgentUnreachable(agentStatus.value))

  // The node a confirmation names: the hostname of the agent that reports this container.
  const nodeName = computed(() => containerAgent.value?.hostname ?? null)

  // Gates the terminal action and the CPU/Mem sampling. For stats it gates the query and the
  // rendered readings alike: disabling a query does not evict its cache, so a container that stopped
  // mid-visit would otherwise keep showing the last live sample as if it were still burning CPU.
  const isRunning = computed(() => container.value?.status === 'running')
  // Stop applies to a paused or restarting container too: only an ended one is already stopped.
  const isLive = computed(() => !!container.value && isLiveContainer(containerStatus(container.value)))
  const hasEnded = computed(() => !!container.value && hasContainerEnded(containerStatus(container.value)))

  // runhold.prune.protect is the label the backend enforces (internal/labels). Reading
  // `runhold.protect` instead matches nothing, so a protected container looked unprotected here and
  // the operator only learned otherwise from a 409.
  const isProtected = computed(() => container.value?.labels?.['runhold.prune.protect'] === 'true')

  // A one-off (lib/composeOneOff.ts) is not part of its service's deployment. Linking it to the
  // service would open a workload it is not part of, or a missing one when the project was never
  // brought up.
  const isOneOff = computed(() => isComposeOneOff(container.value))

  // The workload a container belongs to. A Compose container's is the Compose service workload,
  // whose identity is (agent, project, service) — the same tuple the workloads projection groups
  // on. A standalone container is a workload of its own (derive.go standaloneWorkload), so its
  // link leads to the page that container's update state and policy live on.
  const parentWorkloadId = computed(() => {
    const cont = container.value
    if (!cont) return null
    if (cont.serviceId) return swarmWorkloadId(cont.serviceId)
    // A task container whose service is gone, and a one-off: the projection lists neither.
    if (cont.taskId || isOneOff.value || !cont.agentId) return null
    if (cont.composeProject && cont.composeService) return composeWorkloadId(cont.agentId, cont.composeProject, cont.composeService)

    return standaloneWorkloadId(cont.agentId, cont.containerId)
  })

  const parentWorkloadName = computed(() => {
    const cont = container.value
    if (!cont) return null
    if (cont.serviceId) return parentService.value?.name ?? null
    if (ownerType(cont) === 'Compose') return cont.composeService ?? null

    return cont.name
  })

  // The project a Compose parent belongs to, which the breadcrumb prefixes as the workloads list
  // does: two projects can each have a service called `web`.
  const parentWorkloadProject = computed(() => {
    const cont = container.value

    return cont && parentWorkloadId.value && ownerType(cont) === 'Compose' ? cont.composeProject ?? null : null
  })

  return {
    container,
    isPending,
    containerErrored,
    containerNotFound: computed(() => isNotFoundError(containerError.value)),
    parentService,
    parentWorkloadId,
    parentWorkloadName,
    parentWorkloadProject,
    agentStatus,
    nodeName,
    isOffline,
    isRunning,
    isLive,
    hasEnded,
    isProtected,
  }
}
