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
import { formatUtcStamp } from '@/composables/useTimeFormat'
import { hasOfflineTarget, registryAuthFailures, unreachableTargetNodes } from '@/lib/maintenanceOutcome'

interface JobSignal {
  variant: 'danger' | 'warn' | 'info'
  title: string
  body: string
  actionTo?: string
  actionLabel?: string
}

// The failing targets of one registry. The run report carries only the target's image, so the
// registry and the error are the Images record's: an image nobody has checked has no registry
// to name, and is grouped under null.
interface RegistryFailure {
  registry: string | null
  error: string | null
  targets: string[]
}

function groupByRegistry(failures: TargetResult[], images: Image[]): RegistryFailure[] {
  const groups = new Map<string | null, RegistryFailure>()
  for (const target of failures) {
    const image = images.find(img => img.imageRef === target.image)
    const registry = image?.registry ?? null
    const group = groups.get(registry) ?? { registry, error: null, targets: [] }
    group.error ??= image?.failureDetail ?? null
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

  function lastRunFailedBody(run: MaintenanceRun): string {
    const when = formatUtcStamp(run.startedAt)
    const failures = (run.targets ?? [])
      .filter(target => target.result === 'failed' && target.detail)
      .map(target => t('maintenance.detail.signals.lastRunFailed.failure', {
        detail: target.detail,
        target: target.targetName ?? target.service ?? target.image,
      }))
    return failures.length
      ? t('maintenance.detail.signals.lastRunFailed.body', { when, failures: failures.join(', ') })
      : t('maintenance.detail.signals.lastRunFailed.bodyNoDetail', { when })
  }

  function registryBody({ registry, error, targets: names }: RegistryFailure): string {
    const targets = names.join(', ')
    if (!registry) return t('maintenance.detail.signals.registryAuthFailing.bodyNoRegistry', { targets })
    if (!error) return t('maintenance.detail.signals.registryAuthFailing.bodyNoError', { registry, targets })
    return t('maintenance.detail.signals.registryAuthFailing.body', { registry, error, targets })
  }

  // Live signal, distinct from the retrospective one below: this reads the job's *current* target
  // set (job.targetNodes), not the last run's per-target detail strings, so it reflects an agent
  // that went offline since the last run too.
  function offlineTargetSignal(): JobSignal | null {
    const offline = unreachableTargetNodes(job.value?.targetNodes)
    if (!offline.length) return null
    return {
      variant: 'warn',
      title: t('maintenance.detail.signals.targetNodeUnreachable.title'),
      body: t('maintenance.detail.signals.targetNodeUnreachable.body', { hosts: offline.map(n => n.hostname).join(', ') }),
      // Only when there is a node page to send them to: a Compose workload on a plain Docker host
      // has no Swarm node, and a link built from its agent ID would resolve to nothing.
      actionTo: offline.length === 1 && offline[0]!.nodeId ? `/nodes/${offline[0]!.nodeId}` : undefined,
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
      list.push({ variant: 'danger', title: t('maintenance.detail.signals.registryAuthFailing.title'), body: registryBody(group) })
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
