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

import { computed, ref, toValue, watch, type MaybeRefOrGetter } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { containerKeys, listAllContainers, type Container } from '@/api/containers'
import { errorMessage } from '@/api/errors'
import { readableTaskName } from '@/lib/taskName'
import { useNodeNames } from './useNodeNames'

/** The selection that streams the service's aggregated logs rather than one task's container. */
export const ALL_LOG_SOURCES = 'all'

export interface LogSource {
  /** The container whose logs this source streams. */
  value: string
  label: string
}

// The same short task ID useLogLineFormat names a slotless task by.
const TASK_ID_SHORT = 12

// Docker's container name already tells two slots, and a replaced task from its successor, apart.
// Only the task ID is shortened, and a global task's node ID is read as its host.
function sourceLabel(container: Container, hostOf: (nodeId: string) => string | null): string {
  const name = readableTaskName(container.name, hostOf, TASK_ID_SHORT)

  return container.status === 'running' ? name : `${name} · ${container.status}`
}

const byName = new Intl.Collator(undefined, { numeric: true })

// Running containers lead, since those are the ones still writing; then by name, which keeps a
// slot's replaced tasks together; then the newest first.
function compareSources(a: Container, b: Container): number {
  const running = Number(b.status === 'running') - Number(a.status === 'running')
  if (running) return running
  const name = byName.compare(a.name, b.name)
  if (name) return name

  return (b.createdAt ?? '').localeCompare(a.createdAt ?? '')
}

/**
 * The tasks a service's Logs tab can stream one at a time: every container of the service still in
 * inventory, exited ones included. The container inventory, not the task list, is what answers
 * that: the task list holds only each slot's current task, and a task row can outlive a pruned
 * container whose logs the container logs endpoint would refuse.
 *
 * The list is keyed under containerKeys.all, so the event stream's inventory invalidations refresh
 * it. A refetch that fails keeps the last good list, and with it the selection; a selection whose
 * container a successful refetch no longer lists falls back to the aggregated stream.
 */
export function useLogSources(input: {
  /** True while the list is worth fetching: the Logs tab is showing a service. */
  enabled: MaybeRefOrGetter<boolean>
  serviceId: MaybeRefOrGetter<string | null | undefined>
  /** The service's name, which is what the aggregated stream is labelled. */
  title: MaybeRefOrGetter<string>
}) {
  const { t } = useI18n()
  const { nameOf } = useNodeNames()
  const selected = ref<string>(ALL_LOG_SOURCES)

  const active = computed(() => toValue(input.enabled) && !!toValue(input.serviceId))

  const query = useQuery({
    queryKey: computed(() => containerKeys.inventory({ serviceId: toValue(input.serviceId) ?? undefined })),
    // The filter is read from the key it was handed, so a list always lands in the entry it is for.
    queryFn: ({ signal, queryKey }) => listAllContainers(queryKey[2], signal),
    enabled: active,
  })

  // A disabled query still hands back whatever its key holds, and with no service the key is the
  // unfiltered inventory the Containers page caches: a container target would offer every
  // container on the cluster as one of its tasks.
  const data = computed(() => (active.value ? query.data.value : undefined))

  const sources = computed<LogSource[]>(() => (
    [...(data.value?.items ?? [])]
      .sort(compareSources)
      .map((container) => ({ value: container.containerId, label: sourceLabel(container, nameOf.value) }))
  ))

  const selectedLabel = computed(() => (
    sources.value.find((source) => source.value === selected.value)?.label ?? toValue(input.title)
  ))

  // Only a failure with no list to fall back on is reported: a failed refetch leaves the last good
  // list standing, and saying the list is unavailable beside it would be wrong.
  const sourcesError = computed(() => (
    active.value && query.error.value && !data.value ? errorMessage(query.error.value, t('drawer.logs.sourcesError')) : null
  ))

  // One instance has nothing to choose between, and the spec omits the selector for it.
  const showSelector = computed(() => sources.value.length >= 2)

  function retrySources() {
    void query.refetch()
  }

  watch(sources, (list) => {
    if (!data.value || selected.value === ALL_LOG_SOURCES) return
    if (!list.some((source) => source.value === selected.value)) selected.value = ALL_LOG_SOURCES
  })

  // Another service's containers are never a choice for this one.
  watch(() => toValue(input.serviceId), () => {
    selected.value = ALL_LOG_SOURCES
  })

  return {
    sources,
    selected,
    selectedLabel,
    // The key is shared with the Containers page while there is no service, and so is its loading
    // state: only this target's own fetch is a reason to show the selector as loading.
    sourcesLoading: computed(() => active.value && query.isLoading.value),
    sourcesError,
    retrySources,
    showSelector,
  }
}
