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
import { Boxes, Server } from '@lucide/vue'
import type { Container } from '@/api/containers'
import type { Task } from '@/api/tasks'
import { ownerType } from '@/components/detail/ownerType'
import { isAgentUnreachable } from '@/composables/useAgentReachability'
import { containerStatus, isUnhealthy } from '@/lib/containerStatus'
import { formatDateTime } from '@/composables/useTimeFormat'
import { taskReachedDesired } from '@/lib/statusMap'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import Signal from '@/components/detail/Signal.vue'

const props = defineProps<{
  container: Container
  agentStatus: 'online' | 'degraded' | 'offline' | 'unknown'
  /** This container's Swarm task, if it has one — the source of desired state, and of the exit code
   *  when the container's own inspect has not reported one. */
  swarmTask: Task | undefined
  /** From the inspect document; an unsupported driver exposes no logs to the Docker API. */
  logDriver: string | null
  /** False only when the driver cannot be read back (lib/containerInspect.ts, logDriverReadable). */
  logReadable: boolean | null
  /** What to call the node in the reachability signals. */
  nodeLabel: string
  /** The workload page this container's parent resolves to, for the Swarm signal's link. */
  parentWorkloadId: string | null
  parentWorkloadName: string | null
}>()

const emit = defineEmits<{
  openNode: []
  openParentWorkload: []
}>()

const { t } = useI18n()

const owner = computed(() => ownerType(props.container))
const isOffline = computed(() => isAgentUnreachable(props.agentStatus))
const isDegraded = computed(() => props.agentStatus === 'degraded')

// Always shown: what owns this container decides whether acting on it directly is the right move at
// all (ui/actions-and-edge-cases.md, "Ownership-aware").
const ownerSignal = computed(() => {
  if (owner.value === 'Swarm') {
    return { variant: 'warn' as const, title: t('containers.detail.ownership.swarm.title'), body: t('containers.detail.ownership.swarm.body') }
  }
  if (owner.value === 'Compose') {
    return { variant: 'info' as const, title: t('containers.detail.ownership.compose.title'), body: t('containers.detail.ownership.compose.body') }
  }

  return { variant: 'info' as const, title: t('containers.detail.ownership.standalone.title'), body: t('containers.detail.ownership.standalone.body') }
})

interface StateSignal { variant: 'danger' | 'warn' | 'info' | 'ok'; title: string; body: string; actionType?: 'node' }

// The reading the badge shows, with the task's state from the Task when the container row has none
// yet: failed is a danger, a deliberate stop or a replaced task is neutral, a clean exit needs no
// banner at all.
const reading = computed(() => containerStatus({
  ...props.container,
  taskState: props.container.taskState ?? props.swarmTask?.currentState,
  taskDesiredState: props.container.taskDesiredState ?? props.swarmTask?.desiredState,
}))

const desiredRunning = computed(() => (props.container.taskDesiredState ?? props.swarmTask?.desiredState) === 'running')

// When the run ended, in local time: the container's own record first, its Swarm task's otherwise.
const finished = computed(() => {
  const at = props.container.finishedAt ?? props.swarmTask?.finishedAt
  return at ? formatDateTime(at) : null
})

// fallow-ignore-next-line complexity
function readingSignal(code: number | string): StateSignal | null {
  const { status, error, startedAt } = props.container
  if (status === 'created' && error) {
    return { variant: 'danger', title: t('containers.detail.signals.startFailed.title'), body: t('containers.detail.signals.startFailed.body', { error }) }
  }
  const time = finished.value
  switch (reading.value) {
    case 'failed':
      return { variant: 'danger', title: t('containers.detail.signals.failed.title'), body: time ? t('containers.detail.signals.failed.bodyFinished', { code, time }) : t('containers.detail.signals.failed.body', { code }) }
    case 'stopped':
      return { variant: 'info', title: t('containers.detail.signals.stopped.title'), body: time ? t('containers.detail.signals.stopped.bodyFinished', { code, time }) : t('containers.detail.signals.stopped.body', { code }) }
    case 'replaced':
      return { variant: 'info', title: t('containers.detail.signals.replaced.title'), body: t('containers.detail.signals.replaced.body') }
    case 'pending':
      // A created container that never ran, with no Swarm task bringing it up, is not starting:
      // nothing is on its way until someone starts it.
      return startedAt || desiredRunning.value
        ? { variant: 'info', title: t('containers.detail.signals.starting.title'), body: t('containers.detail.signals.starting.body') }
        : { variant: 'info', title: t('containers.detail.signals.notStarted.title'), body: t('containers.detail.signals.notStarted.body') }
    default:
      return null
  }
}


// State signals, most-urgent first.
// fallow-ignore-next-line complexity
const signals = computed(() => {
  const result: StateSignal[] = []
  if (isOffline.value) {
    result.push({ variant: 'warn', title: t('containers.detail.signals.agentOffline.title'), body: t('containers.detail.signals.agentOffline.body', { node: props.nodeLabel }), actionType: 'node' })
  } else if (isDegraded.value) {
    result.push({ variant: 'warn', title: t('containers.detail.signals.agentDegraded.title'), body: t('containers.detail.signals.agentDegraded.body', { node: props.nodeLabel }) })
  }
  const code = props.container.exitCode ?? props.swarmTask?.exitCode ?? '?'
  if (props.container.oomKilled) {
    result.push({ variant: 'danger', title: t('containers.detail.signals.oomKilled.title'), body: t('containers.detail.signals.oomKilled.body') })
  }
  const banner = readingSignal(code)
  if (banner) result.push(banner)
  // The inventory carries the health status, never a probe's output (containers.md), so the signal
  // names the state and sends the operator to the Health checks section and the logs.
  if (isUnhealthy(props.container)) {
    result.push({ variant: 'warn', title: t('containers.detail.signals.unhealthy.title'), body: t('containers.detail.signals.unhealthy.body') })
  }
  const task = props.swarmTask
  if (task && !taskReachedDesired(task.currentState, task.desiredState)) {
    result.push({ variant: 'info', title: t('containers.detail.signals.desiredMismatch.title'), body: t('containers.detail.signals.desiredMismatch.body', { current: task.currentState, desired: task.desiredState }) })
  }
  if (props.logDriver && props.logReadable === false) {
    result.push({ variant: 'warn', title: t('containers.detail.signals.unsupportedLogDriver.title'), body: t('containers.detail.signals.unsupportedLogDriver.body', { driver: props.logDriver }) })
  }

  return result
})
</script>

<template>
  <div class="signal-stack">
    <Signal
      :variant="ownerSignal.variant"
      :title="ownerSignal.title"
    >
      {{ ownerSignal.body }}
      <!-- Only Swarm's signal carries the way to the parent: it is the nudge toward the
           service-level action. Every owner's link lives in the Ownership card. -->
      <template
        v-if="owner === 'Swarm' && parentWorkloadId && parentWorkloadName"
        #action
      >
        <ActionBtn
          :icon="Boxes"
          :label="t('containers.detail.action.openNamedWorkload', { name: parentWorkloadName })"
          @click="emit('openParentWorkload')"
        />
      </template>
    </Signal>
    <Signal
      v-for="(sig, i) in signals"
      :key="i"
      :variant="sig.variant"
      :title="sig.title"
    >
      {{ sig.body }}
      <template
        v-if="sig.actionType === 'node' && container.nodeId"
        #action
      >
        <ActionBtn
          :icon="Server"
          :label="t('containers.detail.action.openNode')"
          @click="emit('openNode')"
        />
      </template>
    </Signal>
  </div>
</template>
