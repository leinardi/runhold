<!--
  - This file is part of Runhold.
  -
  - Copyright (c) 2026 Roberto Leinardi
  -
  - Runhold is free software: you can redistribute it and/or modify
  - it under the terms of the GNU General Public License as published by
  - the Free Software Foundation, either version 3 of the License, or
  - (at your option) any later version.
  -
  - Runhold is distributed in the hope that it will be useful,
  - but WITHOUT ANY WARRANTY; without even the implied warranty of
  - MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
  - GNU General Public License for more details.
  -
  - You should have received a copy of the GNU General Public License
  - along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
  -->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { Activity, Info } from '@lucide/vue'
import { agentReadKeys } from '@/api/agentReads'
import { getContainerStats, type Container, type ContainerStats } from '@/api/containers'
import type { Task } from '@/api/tasks'
import { formatCpuPercent, formatMemory } from '@/lib/statsFormat'
import { ownerType } from '@/components/detail/ownerType'
import Section from '@/components/detail/Section.vue'
import KV from '@/components/detail/KV.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import { containerStatus } from '@/lib/containerStatus'

const props = defineProps<{
  container: Container
  /** This container's Swarm task, if it has one — the source of desired state, and of the exit code
   *  when the container's own inspect has not reported one. */
  swarmTask: Task | undefined
}>()

const { t } = useI18n()

const containerId = computed(() => props.container.containerId)
const isRunning = computed(() => props.container.status === 'running')

// On-demand CPU/Mem (v0.5): the agent samples this container per request, so the reading exists only
// while the page is open. A stopped container is not polled — there is nothing to sample.
const STATS_POLL_MS = 5000
const { data: statsData, isPending: statsPending } = useQuery({
  queryKey: computed(() => agentReadKeys.statsContainer(containerId.value)),
  queryFn: ({ signal }) => getContainerStats(containerId.value, signal),
  enabled: isRunning,
  refetchInterval: STATS_POLL_MS,
})

// The single gate every stats-derived field reads from: a sample counts as live only while the
// container is running and the first fetch has landed. Disabling a query does not evict its cache,
// so a container that stopped mid-visit would otherwise keep showing the last live sample as if it
// were still burning CPU.
const liveStats = computed(() =>
  (isRunning.value && !statsPending.value ? statsData.value : undefined),
)

// A stopped container reads "—" without ever making a request.
const cpuText = computed(() => formatCpuPercent(liveStats.value?.cpuPercent))
const memText = computed(() =>
  formatMemory(liveStats.value?.memoryBytes, liveStats.value?.memoryLimitBytes),
)

// Explains an em dash on a container that is running: the agent reached the engine but could not
// sample it. A stopped container needs no note — the state badge above already says why. A reading
// the engine could not confirm as this container's own keeps its figures and says why they may
// cover the whole engine.
const accountingNotes: Record<NonNullable<ContainerStats['accountingWarning']>, () => string> = {
  cgroup_driver_none: () => t('containers.detail.stats.accounting.cgroup_driver_none'),
  cgroup_driver_unknown: () => t('containers.detail.stats.accounting.cgroup_driver_unknown'),
  engine_info_failed: () => t('containers.detail.stats.accounting.engine_info_failed'),
  agent_unchecked: () => t('containers.detail.stats.accounting.agent_unchecked'),
}
const statsNote = computed(() => {
  const stats = liveStats.value
  if (stats?.error) return t('containers.detail.stats.unavailable')
  if (stats?.accountingWarning) return accountingNotes[stats.accountingWarning]()

  return null
})

// fallow-ignore-next-line complexity
const rows = computed(() => {
  const cont = props.container
  const task = props.swarmTask
  const result: { k: string; v?: string | null; mono?: boolean; slot?: string }[] = [
    { k: t('containers.detail.fields.status'), slot: 'state' },
    { k: t('containers.detail.fields.health'), v: cont.healthStatus ?? null },
    { k: t('containers.detail.fields.restartCount'), v: String(cont.restartCount), mono: true },
  ]
  if (ownerType(cont) === 'Swarm' && task) result.push({ k: t('containers.detail.fields.desiredState'), v: task.desiredState, mono: true })
  // A running or paused container's exit code is the engine's placeholder 0, not an exit (QA-199);
  // a restarting one's is the exit that set it restarting.
  const exitCode = ['running', 'paused'].includes(containerStatus(cont)) ? null : (cont.exitCode ?? task?.exitCode)
  if (exitCode != null) result.push({ k: t('containers.detail.fields.exitCode'), v: String(exitCode), mono: true })
  if (cont.oomKilled) result.push({ k: t('containers.detail.fields.oomKilled'), v: t('containers.detail.fields.oomKilledYes') })
  if (cont.error) result.push({ k: t('containers.detail.fields.error'), v: cont.error })
  if (task?.error) result.push({ k: t('containers.detail.fields.taskError'), v: task.error })
  result.push(
    { k: t('containers.detail.fields.cpuPct'), v: cpuText.value, mono: true },
    { k: t('containers.detail.fields.memUsage'), v: memText.value, mono: true },
  )

  return result
})
</script>

<template>
  <Section :title="t('containers.detail.sections.runtime')">
    <template #icon>
      <Activity :size="16" />
    </template>
    <KV :rows="rows">
      <template #state>
        <StatusBadge :status="containerStatus(container)" />
      </template>
    </KV>
    <div
      v-if="statsNote"
      class="spec-note"
    >
      <Info :size="13" />
      <span>{{ statsNote }}</span>
    </div>
  </Section>
</template>
