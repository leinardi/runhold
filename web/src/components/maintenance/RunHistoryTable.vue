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
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { ChevronDown, Loader2 } from '@lucide/vue'
import { maintenanceKeys, getMaintenanceRun, type MaintenanceRun } from '@/api/maintenance'
import { runStatusToOutcome, triggerLabel, durationLabel } from '@/lib/maintenanceOutcome'
import RunOutcome from './RunOutcome.vue'
import RelTime from '@/components/RelTime.vue'
import TargetResultsTable from './TargetResultsTable.vue'

const props = defineProps<{
  runs: MaintenanceRun[]
}>()

const { t } = useI18n()

const expandedRunId = ref<string | null>(null)

function toggle(runId: string) {
  expandedRunId.value = expandedRunId.value === runId ? null : runId
}

const { data: detailRun, isPending: detailPending } = useQuery({
  queryKey: computed(() => maintenanceKeys.run(expandedRunId.value ?? '')),
  queryFn: ({ signal }) => getMaintenanceRun(expandedRunId.value!, signal),
  enabled: computed(() => !!expandedRunId.value),
})

const expandedTargets = computed(() => detailRun.value?.targets ?? [])
</script>

<template>
  <table class="tbl runhist-tbl">
    <thead>
      <tr>
        <th>{{ t('maintenance.history.col.when') }}</th>
        <th>{{ t('maintenance.history.col.trigger') }}</th>
        <th>{{ t('maintenance.history.col.result') }}</th>
        <th class="num">
          {{ t('maintenance.history.col.duration') }}
        </th>
        <th aria-hidden="true" />
      </tr>
    </thead>
    <tbody>
      <template v-for="run in props.runs" :key="run.runId">
        <tr
          class="rowlink"
          tabindex="0"
          role="button"
          :aria-expanded="expandedRunId === run.runId"
          @click="toggle(run.runId)"
          @keydown.enter="toggle(run.runId)"
        >
          <td><RelTime :value="run.startedAt" /></td>
          <td class="mono">
            {{ triggerLabel(run) }}
          </td>
          <td>
            <span v-if="run.status === 'running'" class="running-badge">
              <Loader2 :size="13" class="spin" aria-hidden="true" />
              {{ t('maintenance.outcome.running') }}
            </span>
            <RunOutcome v-else :outcome="runStatusToOutcome(run.status)" />
          </td>
          <td class="num mono">
            {{ durationLabel(run) }}
          </td>
          <td class="rh-chev">
            <ChevronDown :size="14" :class="{ rotated: expandedRunId === run.runId }" aria-hidden="true" />
          </td>
        </tr>
        <tr v-if="expandedRunId === run.runId" class="rh-expand">
          <td colspan="5">
            <div v-if="detailPending" class="rh-loading">
              <Loader2 :size="14" class="spin" aria-hidden="true" />
              {{ t('common.loading') }}
            </div>
            <TargetResultsTable v-else :rows="expandedTargets" />
          </td>
        </tr>
      </template>
      <tr v-if="!props.runs.length">
        <td colspan="5" class="empty-cell">
          {{ t('maintenance.history.empty') }}
        </td>
      </tr>
    </tbody>
  </table>
</template>

<style scoped>
.mono {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
}

.num {
  text-align: right;
  font-variant-numeric: tabular-nums;
}

.rh-chev {
  width: 24px;
  text-align: center;
  color: var(--fg-faint);
}

.rh-chev svg {
  transition: transform var(--dur-fast) var(--ease-out);
}

.rh-chev svg.rotated {
  transform: rotate(180deg);
}

.rh-expand td {
  background: var(--surface-1);
  padding: 0 !important;
}

.rh-loading {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-4);
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

.running-badge {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  font-size: var(--text-caption);
  font-weight: var(--weight-medium);
  color: var(--info-fg);
}

.spin {
  animation: spin 1s linear infinite;
}

@keyframes spin {
  to { transform: rotate(360deg); }
}

.empty-cell {
  text-align: center;
  color: var(--fg-muted);
  padding: var(--space-6) !important;
}
</style>
