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
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { agentReadKeys } from '@/api/agentReads'
import { inspectContainer } from '@/api/containers'
import { inspectService } from '@/api/services'
import {
  inspectCpuLimit,
  inspectEnvNames,
  inspectExposedPorts,
  inspectLogDriver,
  inspectLogReadable,
  inspectMounts,
  inspectNetworks,
  inspectPath,
  inspectPorts,
  serviceCpuReservation,
} from '@/lib/containerInspect'
import { formatFixed } from '@/lib/numberFormat'
import { formatMemorySize } from '@/lib/statsFormat'

/**
 * The container's inspect document, read as the facts the sections display.
 *
 * The inspect is one read shared by several callers — the section grid shows most of these, and the
 * signal stack reads the log driver — so it is a composable rather than a block of computeds inside
 * whichever component happened to need it first. They share the query key, so it is one fetch.
 */
export function useContainerInspectFacts(
  containerId: MaybeRefOrGetter<string>,
  serviceId: MaybeRefOrGetter<string | null | undefined> = null,
) {
  const { t } = useI18n()
  const id = computed(() => toValue(containerId))
  const parentServiceId = computed(() => toValue(serviceId) ?? '')

  const { data: inspect } = useQuery({
    queryKey: computed(() => agentReadKeys.inspectContainer(id.value)),
    queryFn: ({ signal }) => inspectContainer(id.value, signal),
  })

  // A Swarm task's CPU reservation lives on its service's spec, not in its container's HostConfig.
  // Same key as the workload detail's own inspect, so a page that has both reads it once.
  const { data: serviceInspect } = useQuery({
    queryKey: computed(() => agentReadKeys.inspectService(parentServiceId.value)),
    queryFn: ({ signal }) => inspectService(parentServiceId.value, signal),
    enabled: computed(() => !!parentServiceId.value),
  })

  function field<T>(path: string[]): T | undefined {
    return inspectPath<T>(inspect.value, path)
  }

  const envNames = computed(() => inspectEnvNames(inspect.value))
  const logDriver = computed(() => inspectLogDriver(inspect.value))
  const logReadable = computed(() => inspectLogReadable(inspect.value))
  const mounts = computed(() => inspectMounts(inspect.value))
  const networks = computed(() => inspectNetworks(inspect.value))
  const publishedPorts = computed(() => inspectPorts(inspect.value))
  const exposedPorts = computed(() => inspectExposedPorts(inspect.value))
  const workdir = computed(() => field<string>(['Config', 'WorkingDir']) ?? null)

  const entrypoint = computed(() => {
    const value = field<string | string[]>(['Config', 'Entrypoint'])
    if (!value) return null

    return Array.isArray(value) ? value.join(' ') : value
  })

  const command = computed(() => {
    const value = field<string | string[]>(['Config', 'Cmd'])
    if (!value) return null

    return Array.isArray(value) ? value.join(' ') : value
  })

  const cpuLimit = computed(() => {
    const cores = inspectCpuLimit(inspect.value)

    return cores === null ? null : t('containers.detail.cores', { n: formatFixed(cores, 2) })
  })

  // Docker writes 0 for "not set"; only a positive figure is one somebody declared.
  function memorySize(key: 'Memory' | 'MemoryReservation'): string | null {
    const bytes = field<number>(['HostConfig', key])

    return bytes && bytes > 0 ? formatMemorySize(bytes) : null
  }

  const memLimit = computed(() => memorySize('Memory'))
  const memReservation = computed(() => memorySize('MemoryReservation'))

  const cpuReservation = computed(() => {
    const cores = parentServiceId.value ? serviceCpuReservation(serviceInspect.value) : null

    return cores === null ? null : t('containers.detail.cores', { n: formatFixed(cores, 2) })
  })

  return {
    envNames,
    entrypoint,
    command,
    workdir,
    logDriver,
    logReadable,
    cpuLimit,
    memLimit,
    cpuReservation,
    memReservation,
    mounts,
    networks,
    publishedPorts,
    exposedPorts,
  }
}
