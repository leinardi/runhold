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
import { formatDigest } from '@/lib/digest'
import { formatDateTime } from '@/composables/useTimeFormat'

const props = defineProps<{
  runs: RefreshRun[]
}>()

const { t } = useI18n()

const maxDetailLen = 60

function fmtDetail(detail: string | null | undefined): string {
  if (!detail) return '—'
  return detail.length > maxDetailLen ? `${detail.slice(0, maxDetailLen)}…` : detail
}

const rows = computed(() => props.runs)

// The chip's word is the outcome itself; the hint is what an operator has to know to act on it.
// `timeout` is the one that most needs saying out loud: it does not mean the refresh failed, it
// means nobody can say what it did.
const outcomeHints = computed<Record<string, string>>(() => ({
  applied: t('workloads.refreshHistory.outcome.applied'),
  skipped: t('workloads.refreshHistory.outcome.skipped'),
  failed: t('workloads.refreshHistory.outcome.failed'),
  partial: t('workloads.refreshHistory.outcome.partial'),
  timeout: t('workloads.refreshHistory.outcome.timeout'),
}))

const outcomeLabels = computed<Record<RefreshRun['outcome'], string>>(() => ({
  applied: t('workloads.refreshHistory.outcomeLabel.applied'),
  skipped: t('workloads.refreshHistory.outcomeLabel.skipped'),
  failed: t('workloads.refreshHistory.outcomeLabel.failed'),
  partial: t('workloads.refreshHistory.outcomeLabel.partial'),
  timeout: t('workloads.refreshHistory.outcomeLabel.timeout'),
}))

function outcomeHint(outcome: string): string | undefined {
  return outcomeHints.value[outcome]
}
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
            {{ formatDateTime(run.startedAt) }}
          </td>
          <td :data-label="t('workloads.refreshHistory.col.outcome')">
            <span
              class="outcome-chip"
              :class="`outcome--${run.outcome}`"
              :title="outcomeHint(run.outcome)"
            >{{ outcomeLabels[run.outcome] ?? run.outcome }}</span>
          </td>
          <td :data-label="t('workloads.refreshHistory.col.actor')">
            {{ run.actor }}
          </td>
          <td
            class="mono dig"
            :data-label="t('workloads.refreshHistory.col.oldDigest')"
          >
            {{ formatDigest(run.oldDigest) }}
          </td>
          <td
            class="mono dig"
            :data-label="t('workloads.refreshHistory.col.newDigest')"
          >
            {{ formatDigest(run.newDigest) }}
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

/* A mixed result is a degradation Runhold observed: part of the workload moved and part did not. */
.outcome--partial {
  background: var(--warn-bg);
  color: var(--warn);
}

/*
 * Neutral, not amber, and the difference is deliberate: a timeout is the absence of knowledge, not
 * a degraded outcome, and colouring it like a warning would claim the refresh went badly rather
 * than that nobody knows what it did. The neutral chip background is the one `skipped` already
 * uses; the subtler foreground is what tells the two apart, the same way ActivityRow renders an
 * indeterminate audit result.
 */
.outcome--timeout {
  background: var(--surface-3);
  color: var(--fg-subtle);
}

/* No global .mono exists, so the class needs a rule in scope. */
.mono {
  font-family: var(--font-mono);
}

/* As the Instances Digest cell writes a digest. */
.dig {
  font-size: var(--text-caption);
  color: var(--fg-muted);
}
</style>
