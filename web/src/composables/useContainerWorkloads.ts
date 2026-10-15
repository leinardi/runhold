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
import { serviceKeys, listServices, type Service } from '@/api/services'
import { workloadKeys, listWorkloads, type Workload } from '@/api/workloads'
import type { Container } from '@/api/containers'
import type { CardWorkload } from '@/components/ContainerCard.vue'
import type { UpdateBadgeProps } from '@/components/UpdateBadge.vue'
import type { ReleaseInfo } from '@/lib/releaseStatus'
import { composeWorkloadId, standaloneWorkloadId } from '@/lib/workloadId'

// Strip Swarm-task suffix: "service.slot.taskid" → "service"
const TASK_NAME_RE = /^(.+)\.(\d+)\.([a-z0-9]+)$/

function baseWorkloadName(name: string): string {
  const m = TASK_NAME_RE.exec(name)
  return m ? m[1]! : name
}

// The card shows no badge at all until a check has answered: an absent state is not "current".
function cardUpdate(
  state: string | null | undefined,
  decision: string | null | undefined,
  reason: string | null | undefined,
  release: ReleaseInfo | undefined,
): UpdateBadgeProps | undefined {
  if (!state) return undefined

  return { updateStatus: state, decision: decision ?? undefined, reason: reason ?? undefined, release }
}

// useContainerWorkloads answers, for each container on a list, which workload it belongs to and
// what that workload's image update state is — the card's Update field shows the workload's
// answer, because an update is about the reference a workload declares, not about one instance.
export function useContainerWorkloads() {
  const { data: servicesData } = useQuery({
    queryKey: serviceKeys.list(),
    queryFn: ({ signal }) => listServices({ limit: 200 }, signal),
  })

  // Compose and standalone workloads carry their own update state since v0.6 Phase 6; a Swarm
  // task reads its service's.
  const composeParams = { type: 'compose', limit: 500 } as const
  const { data: composeData } = useQuery({
    queryKey: workloadKeys.list(composeParams),
    queryFn: ({ signal }) => listWorkloads(composeParams, signal),
  })
  const standaloneParams = { type: 'standalone', limit: 500 } as const
  const { data: standaloneData } = useQuery({
    queryKey: workloadKeys.list(standaloneParams),
    queryFn: ({ signal }) => listWorkloads(standaloneParams, signal),
  })

  // One map per source, keyed the way a container names its owner. The service itself is the
  // answer to every question a card asks about it — name, update state, decision, reason.
  const serviceById = computed(() => {
    const byId = new Map<string, Service>()
    for (const svc of servicesData.value?.items ?? []) {
      byId.set(svc.serviceId, svc)
    }

    return byId
  })

  const workloadById = computed(() => {
    const byId = new Map<string, Workload>()
    for (const workload of [...(composeData.value?.items ?? []), ...(standaloneData.value?.items ?? [])]) {
      byId.set(workload.id, workload)
    }

    return byId
  })

  function ownUpdate(workload: Workload | undefined): UpdateBadgeProps | undefined {
    return cardUpdate(workload?.updateState, workload?.updateDecision, workload?.updateReason, workload?.release)
  }

  function swarmWorkload(serviceId: string): CardWorkload {
    const svc = serviceById.value.get(serviceId)

    return {
      id: svc?.name ?? serviceId,
      type: 'swarm',
      update: cardUpdate(svc?.updateState, svc?.decision, svc?.reason, svc?.release),
    }
  }

  function composeWorkload(container: Container, project: string, service: string): CardWorkload {
    const workload = workloadById.value.get(composeWorkloadId(container.agentId, project, service))

    // A Compose workload is named after its service, as the Workloads page shows it; the card's
    // Compose chip already says what kind it is.
    return { id: service, type: 'compose', update: ownUpdate(workload) }
  }

  function workloadFor(container: Container): CardWorkload {
    if (container.serviceId) return swarmWorkload(container.serviceId)
    // Both labels or neither: com.docker.compose.project alone says a container was once
    // associated with a project, not that Compose owns it now — anything can set that label.
    // Grouping a project-label-only container under Compose would promise a service that has no
    // entry to reconcile it.
    if (container.composeProject && container.composeService) {
      return composeWorkload(container, container.composeProject, container.composeService)
    }

    const workload = workloadById.value.get(standaloneWorkloadId(container.agentId, container.containerId))

    return { id: baseWorkloadName(container.name), type: 'standalone', update: ownUpdate(workload) }
  }

  return { serviceById, workloadFor }
}
