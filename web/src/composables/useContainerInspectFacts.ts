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
import { agentReadKeys } from '@/api/agentReads'
import { inspectContainer } from '@/api/containers'
import {
  inspectEnvNames,
  inspectLogDriver,
  inspectMounts,
  inspectNetworks,
  inspectPath,
  inspectPorts,
} from '@/lib/containerInspect'

/** Bytes per unit, for the memory limit's own formatting. */
const KIB = 1024
const MIB = KIB * 1024
const GIB = MIB * 1024

/** Docker's default CFS period, used when a quota is set without one. */
const DEFAULT_CPU_PERIOD = 100000

/**
 * The container's inspect document, read as the facts the sections display.
 *
 * The inspect is one read shared by several callers — the section grid shows most of these, and the
 * signal stack reads the log driver — so it is a composable rather than a block of computeds inside
 * whichever component happened to need it first. They share the query key, so it is one fetch.
 */
export function useContainerInspectFacts(containerId: MaybeRefOrGetter<string>) {
  const id = computed(() => toValue(containerId))

  const { data: inspect } = useQuery({
    queryKey: computed(() => agentReadKeys.inspectContainer(id.value)),
    queryFn: ({ signal }) => inspectContainer(id.value, signal),
  })

  function field<T>(path: string[]): T | undefined {
    return inspectPath<T>(inspect.value, path)
  }

  const envNames = computed(() => inspectEnvNames(inspect.value))
  const logDriver = computed(() => inspectLogDriver(inspect.value))
  const mounts = computed(() => inspectMounts(inspect.value))
  const networks = computed(() => inspectNetworks(inspect.value))
  const publishedPorts = computed(() => inspectPorts(inspect.value))
  const repoDigests = computed(() => field<string[]>(['RepoDigests']) ?? [])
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
    const quota = field<number>(['HostConfig', 'CpuQuota'])
    if (!quota || quota <= 0) return null
    const period = field<number>(['HostConfig', 'CpuPeriod']) ?? DEFAULT_CPU_PERIOD

    return `${(quota / period).toFixed(2)} cores`
  })

  // fallow-ignore-next-line complexity
  const memLimit = computed(() => {
    const bytes = field<number>(['HostConfig', 'Memory'])
    if (!bytes || bytes <= 0) return null
    if (bytes < MIB) return `${bytes}B`
    if (bytes < GIB) return `${(bytes / MIB).toFixed(0)}MB`

    return `${(bytes / GIB).toFixed(1)}GB`
  })

  const platform = computed(() => {
    const os = field<string>(['Os'])
    const arch = field<string>(['Architecture'])
    if (!os && !arch) return null

    return [os, arch].filter(Boolean).join('/')
  })

  return {
    envNames,
    entrypoint,
    command,
    workdir,
    logDriver,
    cpuLimit,
    memLimit,
    mounts,
    networks,
    publishedPorts,
    repoDigests,
    platform,
  }
}
