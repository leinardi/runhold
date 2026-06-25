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
import { useQuery } from '@tanstack/vue-query'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Trash2,
  ScanSearch,
  GitCompare,
  History,
  Search,
  FileCog,
  Plus,
  CheckCircle,
  XCircle,
  AlertTriangle,
} from '@lucide/vue'
import { auditKeys, listAuditEvents } from '@/api/audit'
import ProgressBtn from '@/components/ProgressBtn.vue'
import RelTime from '@/components/RelTime.vue'

const { t } = useI18n()

const { data: auditData } = useQuery({
  queryKey: auditKeys.list({ limit: 20 }),
  queryFn: ({ signal }) => listAuditEvents({ limit: 20 }, signal),
})

const recentRuns = computed(() => auditData.value?.events ?? [])

const pruneBtn = ref<InstanceType<typeof ProgressBtn> | null>(null)
const digestBtn = ref<InstanceType<typeof ProgressBtn> | null>(null)

function runPrune() { pruneBtn.value?.complete() }
function runDigest() { digestBtn.value?.complete() }

function outcomeIcon(result: string) {
  if (result === 'success') return CheckCircle
  if (result === 'failure') return XCircle
  return AlertTriangle
}

function outcomeCls(result: string): string {
  if (result === 'success') return 'outcome-ok'
  if (result === 'failure') return 'outcome-danger'
  return 'outcome-warn'
}
</script>

<template>
  <div class="maintenance">
    <div class="page-head">
      <div>
        <h1>{{ t('maintenance.page.heading') }}</h1>
        <p class="sub">
          {{ t('maintenance.page.sub') }}
        </p>
      </div>
      <div class="actions">
        <button
          class="act-btn secondary"
          aria-disabled="true"
        >
          <Plus :size="15" />
          {{ t('maintenance.action.newJob') }}
        </button>
      </div>
    </div>

    <!-- Prune jobs group -->
    <div class="card card--overflow card--maint">
      <div class="card-h">
        <span class="ico">
          <Trash2
            :size="16"
            :stroke-width="1.75"
          />
        </span>
        <span class="t">{{ t('maintenance.page.pruneJobs') }}</span>
      </div>
      <div class="maint-row">
        <div class="mic">
          <Trash2
            :size="17"
            :stroke-width="1.75"
          />
        </div>
        <div class="job-info">
          <div class="nm">
            {{ t('maintenance.jobs.nodePrune.name') }}
          </div>
          <div class="sc">
            {{ t('maintenance.jobs.nodePrune.schedule') }}
          </div>
        </div>
        <span class="pill ok">{{ t('maintenance.page.enabled') }}</span>
        <div
          class="res"
          style="flex: 1"
        >
          <span class="outcome-ok run-outcome">
            <CheckCircle :size="13" />{{ t('maintenance.jobs.run.succeeded') }}
          </span>
          <span class="faint"> {{ t('maintenance.page.lastRunPending') }}</span> {{ t('maintenance.page.waitingForAgent') }}
        </div>
        <div class="next">
          {{ t('maintenance.jobs.run.next') }} —
        </div>
        <div
          class="qa"
          role="toolbar"
          :aria-label="t('maintenance.jobs.nodePrune.actionsAriaLabel')"
        >
          <ProgressBtn
            ref="pruneBtn"
            size="sm"
            @run="runPrune"
          />
          <button
            class="iconact"
            :title="t('maintenance.action.dryRun')"
            :aria-label="t('maintenance.action.dryRunAriaLabel')"
            aria-disabled="true"
          >
            <Search :size="15" />
          </button>
          <button
            class="iconact"
            :title="t('maintenance.action.viewHistory')"
            :aria-label="t('maintenance.action.viewHistoryAriaLabel')"
            aria-disabled="true"
          >
            <History :size="15" />
          </button>
          <button
            class="iconact"
            :title="t('maintenance.action.viewConfig')"
            :aria-label="t('maintenance.action.viewConfigAriaLabel')"
            aria-disabled="true"
          >
            <FileCog :size="15" />
          </button>
        </div>
      </div>
    </div>

    <!-- Digest refresh jobs group -->
    <div class="card card--overflow card--maint">
      <div class="card-h">
        <span class="ico">
          <GitCompare
            :size="16"
            :stroke-width="1.75"
          />
        </span>
        <span class="t">{{ t('maintenance.page.digestJobs') }}</span>
      </div>
      <div class="maint-row">
        <div class="mic">
          <GitCompare
            :size="17"
            :stroke-width="1.75"
          />
        </div>
        <div class="job-info">
          <div class="nm">
            {{ t('maintenance.jobs.digestRefresh.name') }}
          </div>
          <div class="sc">
            {{ t('maintenance.jobs.digestRefresh.schedule') }}
          </div>
        </div>
        <span class="pill ok">{{ t('maintenance.page.enabled') }}</span>
        <div
          class="res"
          style="flex: 1"
        >
          <span class="outcome-ok run-outcome">
            <CheckCircle :size="13" />{{ t('maintenance.jobs.run.succeeded') }}
          </span>
          <span class="faint"> {{ t('maintenance.page.lastRunPending') }}</span> {{ t('maintenance.page.waitingForRegistry') }}
        </div>
        <div class="next">
          {{ t('maintenance.jobs.run.next') }} —
        </div>
        <div
          class="qa"
          role="toolbar"
          :aria-label="t('maintenance.jobs.digestRefresh.actionsAriaLabel')"
        >
          <ProgressBtn
            ref="digestBtn"
            size="sm"
            @run="runDigest"
          />
          <button
            class="iconact"
            :title="t('maintenance.action.dryRun')"
            :aria-label="t('maintenance.action.dryRunAriaLabel')"
            aria-disabled="true"
          >
            <Search :size="15" />
          </button>
          <button
            class="iconact"
            :title="t('maintenance.action.viewHistory')"
            :aria-label="t('maintenance.action.viewHistoryAriaLabel')"
            aria-disabled="true"
          >
            <History :size="15" />
          </button>
          <button
            class="iconact"
            :title="t('maintenance.action.viewConfig')"
            :aria-label="t('maintenance.action.viewConfigAriaLabel')"
            aria-disabled="true"
          >
            <FileCog :size="15" />
          </button>
        </div>
      </div>
    </div>

    <!-- Scan jobs group -->
    <div class="card card--overflow card--maint">
      <div class="card-h">
        <span class="ico">
          <ScanSearch
            :size="16"
            :stroke-width="1.75"
          />
        </span>
        <span class="t">{{ t('maintenance.page.scanJobs') }}</span>
      </div>
      <div class="maint-row maint-row--unavail">
        <div class="mic">
          <ScanSearch
            :size="17"
            :stroke-width="1.75"
          />
        </div>
        <div class="job-info">
          <div class="nm">
            {{ t('maintenance.jobs.imageScan.name') }}
          </div>
          <div class="sc">
            {{ t('maintenance.jobs.imageScan.schedule') }}
          </div>
        </div>
        <span class="pill neutral">{{ t('maintenance.page.comingSoon') }}</span>
        <div
          class="res faint"
          style="flex: 1"
        >
          {{ t('maintenance.jobs.imageScan.unavailable') }}
        </div>
      </div>
    </div>

    <!-- Recent runs -->
    <div class="card card--overflow">
      <div class="card-h">
        <span class="ico">
          <History
            :size="16"
            :stroke-width="1.75"
          />
        </span>
        <span class="t">{{ t('maintenance.page.recentRuns') }}</span>
        <span class="tz-badge right">{{ t('common.utc') }}</span>
      </div>
      <div class="tbl-wrap">
        <table class="tbl flip">
          <thead>
            <tr>
              <th>{{ t('maintenance.page.tableHeaders.when') }}</th>
              <th>{{ t('maintenance.page.tableHeaders.job') }}</th>
              <th>{{ t('maintenance.page.tableHeaders.result') }}</th>
              <th>{{ t('maintenance.page.tableHeaders.detail') }}</th>
              <th class="num">
                {{ t('maintenance.page.tableHeaders.duration') }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="event in recentRuns"
              :key="event.operationId"
            >
              <td :data-label="t('maintenance.page.tableHeaders.when')">
                <RelTime :value="event.startedAt" />
              </td>
              <td
                :data-label="t('maintenance.page.tableHeaders.job')"
                class="table-strong"
              >
                {{ event.action }}
              </td>
              <td :data-label="t('maintenance.page.tableHeaders.result')">
                <span
                  class="run-outcome"
                  :class="outcomeCls(event.result)"
                >
                  <component
                    :is="outcomeIcon(event.result)"
                    :size="13"
                  />
                  {{ event.result }}
                </span>
              </td>
              <td
                :data-label="t('maintenance.page.tableHeaders.detail')"
                class="subtle"
              >
                {{ event.targetName ?? event.targetType }}
              </td>
              <td
                :data-label="t('maintenance.page.tableHeaders.duration')"
                class="num mono"
              >
                {{ event.endedAt ? Math.round((new Date(event.endedAt).getTime() - new Date(event.startedAt).getTime()) / 1000) + 's' : '—' }}
              </td>
            </tr>
            <tr v-if="!recentRuns.length">
              <td
                colspan="5"
                class="empty-cell"
              >
                {{ t('maintenance.page.noRuns') }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>

<style scoped>
.maintenance {
  display: flex;
  flex-direction: column;
  gap: 0;
}

.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--space-4);
  margin-bottom: var(--space-5);
  line-height: normal;
}

.page-head h1 {
  font-size: var(--text-3xl);
  font-weight: var(--weight-semibold);
  color: var(--fg);
  margin: 0;
  letter-spacing: -0.01em;
}

.sub {
  font-size: var(--text-sm);
  color: var(--fg-subtle);
  margin: 0;
}

.actions {
  display: flex;
  gap: var(--space-1-5);
}

.card--overflow {
  overflow: hidden;
}

.card--maint {
  margin-bottom: var(--space-4);
}

.job-info {
  width: 230px;
}

.maint-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2-5) var(--space-3-5);
  padding: var(--space-3-5) var(--space-4);
  border-bottom: 1px solid var(--border-subtle);
}

.maint-row:last-child {
  border-bottom: none;
}

.maint-row--unavail {
  opacity: 0.6;
}

.mic {
  width: 36px;
  height: 36px;
  flex: none;
  border-radius: var(--radius-md);
  background: var(--surface-3);
  border: 1px solid var(--border-subtle);
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--fg-subtle);
}

.nm {
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  color: var(--fg);
}

.sc {
  font-size: var(--text-caption);
  color: var(--fg-muted);
  margin-top: var(--space-0-5);
}

.res {
  font-size: var(--text-sm);
  color: var(--fg-muted);
  flex: 1 1 200px;
  min-width: 96px;
}

.run-outcome {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  font-size: var(--text-caption);
  font-weight: var(--weight-medium);
}

.outcome-ok { color: var(--ok-fg); }
.outcome-danger { color: var(--danger-fg); }
.outcome-warn { color: var(--warn-fg); }

.next {
  font-size: var(--text-caption);
  color: var(--fg-muted);
  font-family: var(--font-mono);
  white-space: nowrap;
  flex: none;
}

/* Action cluster — wraps to its own right-aligned line when the row runs out
   of room, rather than overflowing the card edge. */
.qa {
  margin-left: auto;
  flex: none;
}

.faint {
  color: var(--fg-faint);
}

.act-btn {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 28px;
  padding: 0 var(--space-3);
  border-radius: var(--radius-md);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  cursor: pointer;
  border: 1px solid var(--border-default);
  white-space: nowrap;
}

.act-btn.secondary {
  background: transparent;
  color: var(--fg-muted);
}

.act-btn.secondary:hover:not([aria-disabled="true"]) {
  background: var(--surface-3);
  color: var(--fg);
}

.act-btn[aria-disabled="true"] {
  opacity: 0.4;
  cursor: not-allowed;
}

.tbl-wrap {
  overflow-x: auto;
}

.table-strong {
  font-weight: var(--weight-semibold);
}

.mono {
  font-family: var(--font-mono);
}

.subtle {
  color: var(--fg-subtle);
}

.empty-cell {
  text-align: center;
  color: var(--fg-muted);
  padding: var(--space-6) !important;
}
</style>
