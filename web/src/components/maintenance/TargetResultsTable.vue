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
import type { TargetResult } from '@/api/maintenance'
import { targetResultToOutcome, wouldLabelKey } from '@/lib/maintenanceOutcome'
import { formatPruneResultDetail } from '@/lib/pruneFormat'
import RunOutcome from './RunOutcome.vue'
import NodeChip from '@/components/NodeChip.vue'

const props = withDefaults(defineProps<{
  rows: TargetResult[]
  maxRows?: number
}>(), {
  maxRows: undefined,
})

const { t } = useI18n()

const visibleRows = computed(() => (props.maxRows ? props.rows.slice(0, props.maxRows) : props.rows))
const hiddenCount = computed(() => props.rows.length - visibleRows.value.length)

function wouldLabel(row: TargetResult): string | undefined {
  const key = wouldLabelKey(row.result)
  // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
  return key ? t(key) : undefined
}

// Prune rows carry a structured per-category breakdown (reclaimed space, categories,
// protect-skips) on `.prune` — render it from that structured data rather than only the
// free-text `.detail` string, so a consumer of TargetResult never has to parse prose to get the
// numbers (maintenance.md §10.6).
function detailText(row: TargetResult): string {
  return row.prune ? formatPruneResultDetail(row.prune) : (row.detail ?? '—')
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
          v-for="(row, index) in visibleRows"
          :key="row.targetId || row.serviceId || index"
        >
          <td
            class="mono"
            :data-label="t('maintenance.targets.col.target')"
          >
            {{ row.targetName || row.service || row.targetId }}
          </td>
          <td :data-label="t('maintenance.targets.col.node')">
            <NodeChip :node-id="row.node" />
          </td>
          <td :data-label="t('maintenance.targets.col.result')">
            <RunOutcome
              :outcome="targetResultToOutcome(row.result)"
              :label="wouldLabel(row)"
            />
          </td>
          <td
            class="subtle"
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
      v-if="hiddenCount > 0"
      class="tgt-more"
    >
      {{ t('maintenance.targets.more', { n: hiddenCount }) }}
    </div>
  </div>
</template>

<style scoped>
.tgt-wrap {
  overflow-x: auto;
}

.mono {
  font-family: var(--font-mono);
  font-size: var(--text-caption);
}

.subtle {
  color: var(--fg-subtle);
  font-size: var(--text-caption);
}

.tgt-more {
  padding: var(--space-2) var(--space-4);
  font-size: var(--text-caption);
  color: var(--fg-muted);
  border-top: 1px solid var(--border-subtle);
}

.empty-cell {
  text-align: center;
  color: var(--fg-muted);
  padding: var(--space-6) !important;
}
</style>
