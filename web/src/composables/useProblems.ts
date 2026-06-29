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
import { useRouter } from 'vue-router'
import { useQuery } from '@tanstack/vue-query'
import { WifiOff, ImageOff } from '@lucide/vue'
import { formatRelative } from '@/composables/useTimeFormat'
import { serviceKeys, listServices } from '@/api/services'
import type { Service } from '@/api/services'
import { agentKeys, listAgents } from '@/api/agents'
import type { Agent } from '@/api/agents'
import { imageKeys, listImages, listFailedImageRefreshHistory } from '@/api/images'
import type { Image, RefreshHistoryList } from '@/api/images'

type Problem = {
  icon: typeof WifiOff
  severity: 'danger' | 'warn'
  title: string
  detail: string
  kind: string
  navigate: () => void
}

// fallow-ignore-next-line complexity
function replicaDeficitProblems(services: Service[], navigate: (id: string) => void): Problem[] {
  return services.flatMap((svc) => {
    const desired = svc.replicasDesired ?? 0
    const running = svc.replicasRunning ?? 0
    if (desired <= 0 || running >= desired) return []
    return [{
      icon: WifiOff,
      severity: 'danger' as const,
      title: svc.name,
      detail: `${running}/${desired} replicas running`,
      kind: 'replica deficit',
      navigate: () => navigate(svc.serviceId),
    }]
  })
}

function agentOfflineProblems(agents: Agent[], navigate: () => void): Problem[] {
  return agents
    .filter((a) => a.status === 'offline' || a.status === 'degraded')
    .map((a) => ({
      icon: WifiOff,
      severity: 'warn' as const,
      title: a.displayName || a.hostname,
      detail: a.status === 'degraded' ? 'docker daemon unreachable' : 'agent offline',
      kind: 'agent offline',
      navigate,
    }))
}

function imageAuthFailedProblems(images: Image[], navigate: () => void): Problem[] {
  return images
    .filter((img) => img.updateState === 'auth-failed')
    .map((img) => ({
      icon: ImageOff,
      severity: 'warn' as const,
      title: img.imageRef,
      detail: img.failureDetail ?? 'registry auth failed',
      kind: 'registry auth failed',
      navigate,
    }))
}

function imageRegistryErrorProblems(images: Image[], navigate: () => void): Problem[] {
  const errorStates = ['forbidden', 'registry-error', 'manifest-mismatch']
  return images
    .filter((img) => img.updateState != null && errorStates.includes(img.updateState))
    .map((img) => ({
      icon: ImageOff,
      severity: 'warn' as const,
      title: img.imageRef,
      detail: img.failureDetail ?? `image refresh failed (${img.updateState})`,
      kind: `image refresh failed (${img.updateState})`,
      navigate,
    }))
}

function imageRefreshFailureProblems(
  history: RefreshHistoryList | undefined,
  navigate: () => void,
): { problems: Problem[]; refs: Set<string> } {
  if (!history) return { problems: [], refs: new Set() }
  const seen = new Set<string>()
  const refs = new Set<string>()
  const problems = history.items
    .filter((run) => {
      if (seen.has(run.serviceId)) return false
      seen.add(run.serviceId)
      refs.add(run.imageRef)
      return true
    })
    .map((run) => {
      const base = run.failureDetail ?? `digest refresh failed (${run.failureClass ?? 'unknown'})`
      const detail = run.startedAt ? `${base} · ${formatRelative(run.startedAt)}` : base
      return {
        icon: ImageOff,
        severity: 'warn' as const,
        title: run.imageRef,
        detail,
        kind: 'refresh failed',
        navigate,
      }
    })
  return { problems, refs }
}

export function useProblems() {
  const router = useRouter()

  const { data: servicesData } = useQuery({
    queryKey: serviceKeys.list(),
    queryFn: ({ signal }) => listServices({ limit: 200 }, signal),
  })

  const { data: agentsData } = useQuery({
    queryKey: agentKeys.list(),
    queryFn: ({ signal }) => listAgents(signal),
  })

  const { data: imagesData } = useQuery({
    queryKey: imageKeys.list(),
    queryFn: ({ signal }) => listImages(signal),
  })

  const { data: failedRefreshData } = useQuery({
    queryKey: imageKeys.failedRefreshHistory(),
    queryFn: ({ signal }) => listFailedImageRefreshHistory(signal),
    staleTime: 30_000,
  })

  const problems = computed<Problem[]>(() => {
    const images = imagesData.value?.items ?? []
    const navigateToImages = () => { void router.push('/resources/images') }

    const { problems: refreshFailures, refs: refreshFailureRefs } =
      imageRefreshFailureProblems(failedRefreshData.value, navigateToImages)

    const nonHistoryImages = images.filter((img) => !refreshFailureRefs.has(img.imageRef))

    return [
      ...replicaDeficitProblems(
        servicesData.value?.items ?? [],
        (id) => { void router.push(`/workloads/${id}`) },
      ),
      ...agentOfflineProblems(
        agentsData.value ?? [],
        () => { void router.push('/nodes') },
      ),
      ...imageAuthFailedProblems(nonHistoryImages, navigateToImages),
      ...imageRegistryErrorProblems(nonHistoryImages, navigateToImages),
      ...refreshFailures,
    ]
  })

  return { problems, count: computed(() => problems.value.length) }
}
