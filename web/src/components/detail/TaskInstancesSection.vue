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
import { useI18n } from 'vue-i18n'
import { Layers } from '@lucide/vue'
import type { Task } from '@/api/tasks'
import { formatDigest } from '@/lib/digest'
import { taskLabel } from '@/lib/taskName'
import { isTerminalTaskState, taskReachedDesired } from '@/lib/statusMap'
import { taskStatus } from '@/lib/containerStatus'
import { formatDateTime } from '@/composables/useTimeFormat'
import Uptime from '@/components/Uptime.vue'
import Section from '@/components/detail/Section.vue'
import NodeChip from '@/components/NodeChip.vue'
import StatusBadge from '@/components/StatusBadge.vue'

const props = defineProps<{
  serviceName: string
  instances: Task[]
}>()

const emit = defineEmits<{ open: [task: Task] }>()

const { t } = useI18n()

// A row with a container opens Container Detail; one without opens the task's own details.
//
// A slot's history rows share its name, so a task that is not the slot's current one also says
// its state and when (QA-130): a screen reader's list of rows otherwise repeats one name per
// replacement. That includes a task still draining (desired shutdown, still running) beside the
// one replacing it.
function openLabel(task: Task): string {
  const name = taskLabel(props.serviceName, task)
  const open = task.containerId
    ? t('workloads.detail.instances.openContainer', { name })
    : t('workloads.detail.instances.openTask', { name })
  if (!isTerminalTaskState(task.currentState) && task.desiredState === 'running') return open

  return task.finishedAt
    ? t('workloads.detail.instances.historyFinished', { open, state: task.currentState, time: formatDateTime(task.finishedAt) })
    : t('workloads.detail.instances.historyStarted', { open, state: task.currentState, time: formatDateTime(task.startedAt ?? task.createdAt) })
}
</script>

<template>
  <Section
    :title="t('workloads.detail.sections.instances')"
    :count="instances.length"
    :pad="false"
  >
    <template #icon>
      <Layers :size="16" />
    </template>
    <template #right>
      <span class="open-hint">{{ t('workloads.detail.instances.openHint') }}</span>
    </template>
    <div class="tbl-wrap">
      <table class="tbl flip instances-tbl">
        <thead>
          <tr>
            <th>{{ t('workloads.detail.tableHeaders.instance') }}</th>
            <th>{{ t('workloads.detail.tableHeaders.node') }}</th>
            <th>{{ t('workloads.detail.tableHeaders.state') }}</th>
            <th>{{ t('workloads.detail.tableHeaders.health') }}</th>
            <th class="num">
              {{ t('workloads.detail.tableHeaders.age') }}
            </th>
            <th>{{ t('workloads.detail.tableHeaders.digest') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="task in instances"
            :key="task.taskId"
            class="rowlink"
            tabindex="0"
            role="button"
            :aria-label="openLabel(task)"
            @click="emit('open', task)"
            @keydown.enter="emit('open', task)"
            @keydown.space.prevent="emit('open', task)"
          >
            <th
              scope="row"
              class="rowhead mono"
              :data-label="t('workloads.detail.tableHeaders.instance')"
            >
              {{ taskLabel(serviceName, task) }}
              <span
                v-if="!task.containerId"
                class="inst-tag"
                :title="t('workloads.detail.noTasks')"
              >{{ t('workloads.detail.instances.taskBadge') }}</span>
            </th>
            <td :data-label="t('workloads.detail.tableHeaders.node')">
              <NodeChip
                v-if="task.nodeId"
                :node-id="task.nodeId"
              />
              <span
                v-else
                class="faint"
              >—</span>
            </td>
            <td :data-label="t('workloads.detail.tableHeaders.state')">
              <StatusBadge :status="taskStatus(task)" />
              <span
                v-if="task.desiredState && !taskReachedDesired(task.currentState, task.desiredState)"
                class="desired-diff"
              >{{ t('workloads.detail.instances.desiredDiff', { state: task.desiredState }) }}</span>
            </td>
            <td :data-label="t('workloads.detail.tableHeaders.health')">
              <span
                v-if="task.error"
                class="mono err-text"
              >{{ task.error }}</span>
              <span
                v-else-if="task.exitCode != null && isTerminalTaskState(task.currentState)"
                class="mono"
              >{{ t('workloads.detail.instances.exitCode', { code: task.exitCode }) }}</span>
              <span
                v-else
                class="faint"
              >—</span>
            </td>
            <td
              class="num"
              :data-label="t('workloads.detail.tableHeaders.age')"
            >
              <!-- A task that completed ran, so when it has no start it ran and ended between two
                   collections: its age is unknown, not its finish time (QA-160). A task that ended
                   otherwise, rejected say, may never have run, so it makes no such claim. -->
              <template v-if="!task.startedAt && task.finishedAt && task.currentState === 'complete'">
                <span
                  class="faint"
                  :title="t('workloads.detail.instances.startNotObserved')"
                ><span aria-hidden="true">—</span><span class="sr-only">{{ t('workloads.detail.instances.startNotObserved') }}</span></span>
                <span class="ended">{{ t('workloads.detail.instances.ended', { time: formatDateTime(task.finishedAt) }) }}</span>
              </template>
              <Uptime
                v-else
                :started-at="task.startedAt"
              />
            </td>
            <td
              class="mono dig"
              :data-label="t('workloads.detail.tableHeaders.digest')"
            >
              {{ formatDigest(task.imageDigest) }}
            </td>
          </tr>
          <tr v-if="!instances.length">
            <td
              colspan="6"
              class="empty-cell"
            >
              {{ t('workloads.detail.noTasks') }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </Section>
</template>

<style scoped src="./detailSection.css"></style>

<style scoped>
.open-hint {
  font-size: var(--text-caption);
  color: var(--fg-faint);
}

.rowhead {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
}

.dig {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--fg-muted);
}

.num {
  text-align: right;
  font-variant-numeric: tabular-nums;
}

.ended {
  display: block;
  font-size: var(--text-caption);
  color: var(--fg-muted);
}

.empty-cell {
  color: var(--fg-muted);
  font-size: var(--text-sm);
  text-align: center;
  padding: var(--space-6) var(--space-4) !important;
}
</style>
