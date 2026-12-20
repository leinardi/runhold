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

import { computed, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import type { Job, MaintenanceRun, TargetResult } from '@/api/maintenance'
import { imageKeys, listImages, type Image } from '@/api/images'
import { agentKeys, listAgents } from '@/api/agents'
import { formatLocalStamp, formatRelative } from '@/composables/useTimeFormat'
import { allTargetNodesUnreachable, hasOfflineTarget, registryAuthFailures, unreachableTargetNodes } from '@/lib/maintenanceOutcome'
import { sameImage } from '@/lib/imageRef'
import { joinNames } from '@/lib/punctuation'
import { controllerText } from '@/lib/controllerText'
import { failureClassLabel } from '@/lib/registryFailure'

interface JobSignal {
  variant: 'danger' | 'warn' | 'info'
  title: string
  body: string
  /** The registry's own words, when the body says them in another language. */
  original?: string
  actionTo?: string
  actionLabel?: string
}

// The failing targets of one registry. The run report carries only the target's image, so the
// registry and the error are the Images record's: an image nobody has checked has no registry
// to name, and is grouped under null.
interface RegistryFailure {
  registry: string | null
  error: { detail: string | null, failureClass: NonNullable<Image['failureClass']> | null }
  targets: string[]
}

function groupByRegistry(failures: TargetResult[], images: Image[]): RegistryFailure[] {
  const groups = new Map<string | null, RegistryFailure>()
  for (const target of failures) {
    // The row is named by base reference; the run line carries the reference the target declares.
    const image = images.find(img => sameImage(img.imageRef, target.image))
    const registry = image?.registry ?? null
    const group = groups.get(registry) ?? { registry, error: { detail: null, failureClass: null }, targets: [] }
    group.error.detail ??= image?.failureDetail ?? null
    group.error.failureClass ??= image?.failureClass ?? null
    group.targets.push(target.targetName ?? target.service ?? target.image)
    groups.set(registry, group)
  }
  return [...groups.values()]
}

// The job page's state signals, most urgent first (docs/features/ui/maintenance.md, State
// signals): each names what it is about — the failing run, the registry and its error, the node.
export function useJobSignals(job: Ref<Job | undefined>, lastRun: Ref<MaintenanceRun | undefined>) {
  const { t } = useI18n()

  const authFailures = computed(() => registryAuthFailures(lastRun.value?.targets))
  const { data: imagesData } = useQuery({
    queryKey: imageKeys.list(),
    queryFn: ({ signal }) => listImages(signal),
    enabled: computed(() => authFailures.value.length > 0),
  })

  // A target names its host, not when it was last heard from; the agent row has that.
  const offlineTargets = computed(() => unreachableTargetNodes(job.value))
  const { data: agentsData } = useQuery({
    queryKey: agentKeys.list(),
    queryFn: ({ signal }) => listAgents(signal),
    enabled: computed(() => offlineTargets.value.length > 0),
  })

  function lastRunFailedBody(run: MaintenanceRun): string {
    const when = formatLocalStamp(run.startedAt)
    const failures = (run.targets ?? [])
      .filter(target => target.result === 'failed' && target.detail)
      .map(target => t('maintenance.detail.signals.lastRunFailed.failure', {
        detail: target.detail,
        target: target.targetName ?? target.service ?? target.image,
      }))
    return failures.length
      ? t('maintenance.detail.signals.lastRunFailed.body', { when, failures: joinNames(failures) })
      : t('maintenance.detail.signals.lastRunFailed.bodyNoDetail', { when })
  }

  function registryBody({ registry, error, targets: names }: RegistryFailure): Pick<JobSignal, 'body' | 'original'> {
    const targets = joinNames(names)
    if (!registry) return { body: t('maintenance.detail.signals.registryAuthFailing.bodyNoRegistry', { targets }) }
    if (!error.detail) return { body: t('maintenance.detail.signals.registryAuthFailing.bodyNoError', { registry, targets }) }
    const { text, original } = controllerText(error.detail, error.failureClass ? failureClassLabel(t, error.failureClass) : error.detail)
    return { body: t('maintenance.detail.signals.registryAuthFailing.body', { registry, error: text, targets }), original }
  }

  // Live signal, distinct from the retrospective one below: this reads the job's *current* target
  // set (job.targetNodes), not the last run's per-target detail strings, so it reflects an agent
  // that went offline since the last run too.
  function offlineTargetSignal(): JobSignal | null {
    const offline = offlineTargets.value
    if (!offline.length) return null
    const agents = agentsData.value ?? []
    const hosts = joinNames(offline.map((node) => {
      const agent = agents.find(a => (node.nodeId ? a.nodeId === node.nodeId : a.agentId === node.agentId))
      const when = formatRelative(agent?.lastSeenAt, Date.now(), { seconds: true })
      return t('maintenance.detail.signals.targetNodeUnreachable.host', { host: node.hostname, when })
    }))
    const all = allTargetNodesUnreachable(job.value)
    // Whatever their number, View node goes to the first node with a page: a target on a plain
    // Docker host has no Swarm node, and a link built from its agent ID would resolve to nothing.
    const firstNode = offline.find(node => node.nodeId)
    return {
      variant: 'warn',
      title: all
        ? t('maintenance.detail.signals.targetNodeUnreachable.titleAll')
        : t('maintenance.detail.signals.targetNodeUnreachable.title'),
      body: all
        ? t('maintenance.detail.signals.targetNodeUnreachable.bodyAll', { hosts })
        : t('maintenance.detail.signals.targetNodeUnreachable.body', { hosts }),
      actionTo: firstNode ? `/nodes/${firstNode.nodeId}` : undefined,
      actionLabel: t('maintenance.detail.signals.targetNodeUnreachable.viewNode'),
    }
  }

  return computed<JobSignal[]>(() => {
    const list: JobSignal[] = []
    if (!job.value) return list
    const run = lastRun.value
    if (run?.status === 'failed') {
      list.push({ variant: 'danger', title: t('maintenance.detail.signals.lastRunFailed.title'), body: lastRunFailedBody(run) })
    }
    for (const group of groupByRegistry(authFailures.value, imagesData.value?.items ?? [])) {
      list.push({ variant: 'danger', title: t('maintenance.detail.signals.registryAuthFailing.title'), ...registryBody(group) })
    }
    const offline = offlineTargetSignal()
    if (offline) list.push(offline)
    if (hasOfflineTarget(run?.targets)) {
      list.push({ variant: 'warn', title: t('maintenance.detail.signals.nodeUnreachable.title'), body: t('maintenance.detail.signals.nodeUnreachable.body') })
    }
    if (!job.value.enabled) {
      list.push({ variant: 'info', title: t('maintenance.detail.signals.jobDisabled.title'), body: t('maintenance.detail.signals.jobDisabled.body') })
    }
    return list
  })
}
