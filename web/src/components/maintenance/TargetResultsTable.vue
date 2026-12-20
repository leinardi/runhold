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
import type { TargetResult } from '@/api/maintenance'
import { targetResultToOutcome, wouldLabelKey } from '@/lib/maintenanceOutcome'
import { formatPruneResultDetail } from '@/lib/pruneFormat'
import RunOutcome from './RunOutcome.vue'
import NodeChip from '@/components/NodeChip.vue'

const props = defineProps<{
  rows: TargetResult[]
  /** A trailing line for the targets the rows do not list, worded by the caller. */
  more?: string | null
  /** The nodes a Swarm service's tasks run on: its line names none of its own. */
  serviceNodes?: (serviceId: string) => string[]
}>()

const { t } = useI18n()

function wouldLabel(row: TargetResult): string | undefined {
  const key = wouldLabelKey(row.result)
  // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
  return key ? t(key) : undefined
}

// Prune rows carry a structured per-category breakdown (reclaimed space, categories,
// protect-skips) on `.prune` — render it from that structured data rather than only the
// free-text `.detail` string, so a consumer of TargetResult never has to parse prose to get the
// numbers (maintenance.md §10.6).
// A Swarm service's line has no node of its own, so it shows where the service runs, when the
// caller knows (QA-188).
function nodesOf(row: TargetResult): string[] {
  if (row.node) return [row.node]
  const serviceId = row.targetType === 'service' ? (row.targetId ?? row.serviceId) : undefined
  return serviceId && props.serviceNodes ? props.serviceNodes(serviceId) : []
}

function detailText(row: TargetResult): string {
  return row.prune ? formatPruneResultDetail(t, row.prune) : (row.detail ?? '—')
}
</script>

<template>
  <div class="tgt-wrap">
    <table class="tbl flip tgt-tbl">
      <thead>
        <tr>
          <th>{{ t('maintenance.targets.col.target') }}</th>
          <th>{{ t('maintenance.targets.col.node') }}</th>
          <th>{{ t('maintenance.targets.col.result') }}</th>
          <th>{{ t('maintenance.targets.col.detail') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="(row, index) in rows"
          :key="row.targetId || row.serviceId || index"
        >
          <td
            class="mono tg"
            :data-label="t('maintenance.targets.col.target')"
          >
            {{ row.targetName || row.service || row.targetId }}
          </td>
          <td :data-label="t('maintenance.targets.col.node')">
            <span
              v-if="nodesOf(row).length"
              class="tgt-nodes"
            >
              <NodeChip
                v-for="nodeId in nodesOf(row)"
                :key="nodeId"
                :node-id="nodeId"
              />
            </span>
            <span
              v-else
              class="faint"
            >—</span>
          </td>
          <td :data-label="t('maintenance.targets.col.result')">
            <RunOutcome
              :outcome="targetResultToOutcome(row.result)"
              :label="wouldLabel(row)"
            />
          </td>
          <td
            class="mono dt"
            :data-label="t('maintenance.targets.col.detail')"
          >
            {{ detailText(row) }}
          </td>
        </tr>
        <tr v-if="!rows.length">
          <td
            colspan="4"
            class="empty-cell"
          >
            {{ t('maintenance.targets.empty') }}
          </td>
        </tr>
      </tbody>
    </table>
    <div
      v-if="more"
      class="tgt-more mono"
    >
      {{ more }}
    </div>
  </div>
</template>

<style scoped>
/* A row with no node (a scan's registry-wide row) says so, as a placement with none does. */
.faint {
  color: var(--fg-faint);
}

.tgt-nodes {
  display: inline-flex;
  flex-wrap: wrap;
  gap: var(--space-1);
}

/* A compact monospace record (maintenance.md, per-target results): tighter cells and a caption
   size than the console's standard table, inside its own bordered frame. */
.tgt-wrap {
  overflow-x: auto;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
}

.tgt-tbl > thead > tr > th {
  position: static;
  color: var(--fg-subtle);
  padding: var(--space-2) var(--space-3);
  background: var(--surface-1);
  border-bottom: 1px solid var(--border-subtle);
}

.tgt-tbl > tbody > tr > td {
  padding: var(--space-2) var(--space-3);
  font-size: var(--text-caption);
  vertical-align: top;
}

.tgt-tbl > tbody > tr:last-child > td {
  border-bottom: none;
}

.tgt-tbl :deep(.run-outcome) {
  white-space: nowrap;
}

.mono {
  font-family: var(--font-mono);
}

.tg {
  font-weight: var(--weight-medium);
  color: var(--fg);
  white-space: nowrap;
}

.dt {
  color: var(--fg-muted);
  overflow-wrap: anywhere;
}

.tgt-more {
  padding: var(--space-2) var(--space-3);
  font-size: var(--text-micro);
  color: var(--fg-faint);
  background: var(--surface-1);
  border-top: 1px solid var(--border-subtle);
}

.empty-cell {
  text-align: center;
  color: var(--fg-muted);
  padding: var(--space-6) !important;
}
</style>
