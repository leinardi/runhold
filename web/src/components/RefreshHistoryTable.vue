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
import type { RefreshRun } from '@/api/services'

const props = defineProps<{
  runs: RefreshRun[]
}>()

const { t } = useI18n()

function fmtDate(iso: string): string {
  return new Date(iso).toLocaleString()
}

const maxDetailLen = 60

function fmtDigest(digest: string | null | undefined): string {
  if (!digest) return '—'
  const bare = digest.includes(':') ? digest.split(':')[1] : digest
  return bare.slice(0, 13)
}

function fmtDetail(detail: string | null | undefined): string {
  if (!detail) return '—'
  return detail.length > maxDetailLen ? `${detail.slice(0, maxDetailLen)}…` : detail
}

const rows = computed(() => props.runs)
</script>

<template>
  <div class="rht-wrap">
    <p
      v-if="rows.length === 0"
      class="rht-empty"
    >
      {{ t('workloads.refreshHistory.empty') }}
    </p>
    <table
      v-else
      class="tbl flip rht-tbl"
    >
      <thead>
        <tr>
          <th>{{ t('workloads.refreshHistory.col.startedAt') }}</th>
          <th>{{ t('workloads.refreshHistory.col.outcome') }}</th>
          <th>{{ t('workloads.refreshHistory.col.actor') }}</th>
          <th>{{ t('workloads.refreshHistory.col.oldDigest') }}</th>
          <th>{{ t('workloads.refreshHistory.col.newDigest') }}</th>
          <th>{{ t('workloads.refreshHistory.col.detail') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="run in rows"
          :key="run.id"
        >
          <td
            class="mono"
            :data-label="t('workloads.refreshHistory.col.startedAt')"
          >
            {{ fmtDate(run.startedAt) }}
          </td>
          <td :data-label="t('workloads.refreshHistory.col.outcome')">
            <span
              class="outcome-chip"
              :class="`outcome--${run.outcome}`"
            >{{ run.outcome }}</span>
          </td>
          <td :data-label="t('workloads.refreshHistory.col.actor')">
            {{ run.actor }}
          </td>
          <td
            class="mono dig"
            :data-label="t('workloads.refreshHistory.col.oldDigest')"
          >
            {{ fmtDigest(run.oldDigest) }}
          </td>
          <td
            class="mono dig"
            :data-label="t('workloads.refreshHistory.col.newDigest')"
          >
            {{ fmtDigest(run.newDigest) }}
          </td>
          <td :data-label="t('workloads.refreshHistory.col.detail')">
            <span
              class="faint"
              :title="run.failureDetail ?? undefined"
            >{{ fmtDetail(run.failureDetail) }}</span>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
.rht-wrap {
  width: 100%;
  overflow-x: auto;
}

.rht-empty {
  color: var(--fg-muted);
  font-size: var(--text-sm);
  padding: var(--space-3) 0;
}

.rht-tbl {
  width: 100%;
}

.outcome-chip {
  display: inline-block;
  padding: 1px var(--space-2);
  border-radius: var(--radius-sm);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
}

.outcome--applied {
  background: var(--ok-bg);
  color: var(--ok);
}

.outcome--skipped {
  background: var(--surface-3);
  color: var(--fg-muted);
}

.outcome--failed {
  background: var(--danger-bg);
  color: var(--danger);
}

.dig {
  font-size: var(--text-xs);
  color: var(--fg-muted);
}
</style>
