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
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { ArrowUpRight, ChevronDown, Loader2 } from '@lucide/vue'
import { maintenanceKeys, getMaintenanceRun, type MaintenanceRun } from '@/api/maintenance'
import { runStatusToOutcome, triggerLabel, durationLabel, runCountsLine } from '@/lib/maintenanceOutcome'
import RunOutcome from './RunOutcome.vue'
import LocalStamp from '@/components/LocalStamp.vue'
import { formatLocalStamp } from '@/composables/useTimeFormat'
import TargetResultsTable from './TargetResultsTable.vue'

const props = defineProps<{
  runs: MaintenanceRun[]
  // A run to auto-expand on mount (e.g. deep-linked via ?runId=) and, if pinnedRunId matches it,
  // scroll into view — the run may not be on the caller's current history page.
  focusRunId?: string | null
  pinnedRunId?: string | null
}>()

const { t } = useI18n()

const expandedRunId = ref<string | null>(props.focusRunId ?? null)

// A row is named for what activating it does, and which run it is.
function rowLabel(run: MaintenanceRun): string {
  const when = formatLocalStamp(run.startedAt)
  return expandedRunId.value === run.runId
    ? t('maintenance.history.collapseAriaLabel', { when })
    : t('maintenance.history.expandAriaLabel', { when })
}

function toggle(runId: string) {
  expandedRunId.value = expandedRunId.value === runId ? null : runId
}

// The route may reuse this component across two different ?runId= deep links (e.g. a notifier
// link clicked while an earlier run report is still open), so focusRunId/pinnedRunId must stay
// reactive rather than only applying once at mount.
watch(() => props.focusRunId, (id) => {
  if (id) expandedRunId.value = id
})

watch(() => props.pinnedRunId, async (id) => {
  if (!id) return
  await nextTick()
  document.querySelector(`[data-run-id="${id}"]`)?.scrollIntoView({ block: 'center' })
}, { immediate: true })

const { data: detailRun, isPending: detailPending } = useQuery({
  queryKey: computed(() => maintenanceKeys.run(expandedRunId.value ?? '')),
  queryFn: ({ signal }) => getMaintenanceRun(expandedRunId.value!, signal),
  enabled: computed(() => !!expandedRunId.value),
})

const expandedTargets = computed(() => detailRun.value?.targets ?? [])
</script>

<template>
  <table class="tbl flip runhist-tbl">
    <thead>
      <tr>
        <th>{{ t('maintenance.history.col.when') }}</th>
        <th>{{ t('maintenance.history.col.trigger') }}</th>
        <th>{{ t('maintenance.history.col.result') }}</th>
        <th>{{ t('maintenance.history.col.summary') }}</th>
        <th class="num">
          {{ t('maintenance.history.col.duration') }}
        </th>
        <th :aria-label="t('maintenance.history.col.links')" />
      </tr>
    </thead>
    <tbody>
      <template
        v-for="run in props.runs"
        :key="run.runId"
      >
        <tr
          class="rowlink"
          :class="{ 'rh-pinned': run.runId === pinnedRunId }"
          tabindex="0"
          role="button"
          :data-run-id="run.runId"
          :aria-expanded="expandedRunId === run.runId"
          :aria-label="rowLabel(run)"
          @click="toggle(run.runId)"
          @keydown.enter="toggle(run.runId)"
        >
          <td
            class="mono subtle"
            :data-label="t('maintenance.history.col.when')"
          >
            <LocalStamp :value="run.startedAt" />
          </td>
          <td
            class="mono"
            :data-label="t('maintenance.history.col.trigger')"
          >
            {{ triggerLabel(t, run) }}
          </td>
          <td :data-label="t('maintenance.history.col.result')">
            <span
              v-if="run.status === 'running'"
              class="running-badge"
            >
              <Loader2
                :size="13"
                class="spin"
                aria-hidden="true"
              />
              {{ t('maintenance.outcome.running') }}
            </span>
            <RunOutcome
              v-else
              :outcome="runStatusToOutcome(run.status)"
            />
          </td>
          <td
            class="mono rh-sum"
            :data-label="t('maintenance.history.col.summary')"
          >
            {{ runCountsLine(t, run) ?? '—' }}
          </td>
          <td
            class="num mono"
            :data-label="t('maintenance.history.col.duration')"
          >
            {{ durationLabel(run) }}
          </td>
          <!-- The trailing cell holds the row's own affordances — a jump link and the expand
               chevron — not data about the run, so it carries no label to read out beside them. -->
          <td class="col-links">
            <span class="rh-links">
              <router-link
                :to="{ path: '/activity', query: { runId: run.runId } }"
                class="act-jump"
                :aria-label="t('maintenance.history.auditAriaLabel', { when: formatLocalStamp(run.startedAt) })"
                @click.stop
                @keydown.enter.stop
              >
                <ArrowUpRight
                  :size="13"
                  aria-hidden="true"
                />
              </router-link>
              <span class="rh-chev">
                <ChevronDown
                  :size="14"
                  :class="{ rotated: expandedRunId === run.runId }"
                  aria-hidden="true"
                />
              </span>
            </span>
          </td>
        </tr>
        <tr
          v-if="expandedRunId === run.runId"
          class="rh-expand"
        >
          <td colspan="6">
            <div
              v-if="detailPending"
              class="rh-loading"
            >
              <Loader2
                :size="14"
                class="spin"
                aria-hidden="true"
              />
              {{ t('common.loading') }}
            </div>
            <template v-else>
              <!-- Same job, so the link reuses this page's run deep link (?runId=); it also opens
                   the run here, since a URL that already names it changes nothing. -->
              <router-link
                v-if="detailRun?.resumedFrom"
                :to="{ query: { runId: detailRun.resumedFrom } }"
                class="rh-resumed"
                @click="expandedRunId = detailRun.resumedFrom"
              >
                <ArrowUpRight
                  :size="13"
                  aria-hidden="true"
                />
                {{ t('maintenance.history.resumedFrom') }}
              </router-link>
              <TargetResultsTable :rows="expandedTargets" />
            </template>
          </td>
        </tr>
      </template>
      <tr v-if="!props.runs.length">
        <td
          colspan="6"
          class="empty-cell"
        >
          {{ t('maintenance.history.empty') }}
        </td>
      </tr>
    </tbody>
  </table>
</template>

<style scoped>
.rh-pinned {
  background: color-mix(in oklch, var(--primary) 6%, transparent);
}

.mono {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
}

.subtle {
  color: var(--fg-subtle);
}

.num {
  text-align: right;
  font-variant-numeric: tabular-nums;
}

.rh-sum {
  color: var(--fg-muted);
  overflow-wrap: anywhere;
}

.col-links {
  text-align: right;
}

.rh-links {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
}

.rh-chev {
  display: inline-flex;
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

.rh-resumed {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  padding: var(--space-3) var(--space-4) 0;
  font-size: var(--text-caption);
  color: var(--fg-muted);
}

.rh-resumed:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 2px;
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
