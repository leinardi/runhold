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
import { useRouter } from 'vue-router'
import { useQuery } from '@tanstack/vue-query'
import { useI18n } from 'vue-i18n'
import { Trash2, ScanSearch, GitCompare, History, Plus, ArrowUpRight } from '@lucide/vue'
import { maintenanceKeys, listJobs, listMaintenanceRuns, type Job } from '@/api/maintenance'
import { useJobRun } from '@/composables/useJobRun'
import { useSession } from '@/composables/useSession'
import BlockedBtn from '@/components/BlockedBtn.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import RelTime from '@/components/RelTime.vue'
import MaintJobRow from '@/components/maintenance/MaintJobRow.vue'
import RunOutcome from '@/components/maintenance/RunOutcome.vue'
import DryRunSheet from '@/components/maintenance/DryRunSheet.vue'
import { runStatusToOutcome, runSummaryLine } from '@/lib/maintenanceOutcome'

const { t } = useI18n()
const router = useRouter()
const { isAdmin } = useSession()
const { runJobNow } = useJobRun()

const { data: jobsData, isPending: jobsPending } = useQuery({
  queryKey: maintenanceKeys.jobs(),
  queryFn: ({ signal }) => listJobs(signal),
})

const { data: runsData } = useQuery({
  queryKey: maintenanceKeys.runs({ limit: 20 }),
  queryFn: ({ signal }) => listMaintenanceRuns({ limit: 20 }, signal),
})

const jobs = computed(() => jobsData.value?.items ?? [])
const recentRuns = computed(() => runsData.value?.items ?? [])

const GROUPS = [
  { type: 'digest_refresh' as const, icon: GitCompare, titleKey: 'maintenance.group.digestRefresh' },
  { type: 'scan' as const, icon: ScanSearch, titleKey: 'maintenance.group.scan' },
  { type: 'prune' as const, icon: Trash2, titleKey: 'maintenance.group.prune' },
]

function jobsForType(type: Job['type']): Job[] {
  return jobs.value.filter(job => job.type === type)
}

const dryRunJob = ref<Job | null>(null)

function openDryRun(job: Job) {
  dryRunJob.value = job
}

function closeDryRun() {
  dryRunJob.value = null
}

// DryRunSheet's "Run now…" must land on the same confirmation as the row's own Run now button
// (MaintJobRow), not execute directly — mirrors MaintenanceJobDetailPage's fix for the same
// bypass, and is what makes the protect-override opt-in reachable from the sheet too.
const pendingRunJob = ref<Job | null>(null)
const showRunConfirm = ref(false)

function runNowFromSheet(job: Job) {
  closeDryRun()
  pendingRunJob.value = job
  showRunConfirm.value = true
}

async function confirmRun(optIn: boolean) {
  showRunConfirm.value = false
  if (!pendingRunJob.value) return
  await runJobNow(pendingRunJob.value.name, { override: optIn })
  pendingRunJob.value = null
}

function cancelRunConfirm() {
  showRunConfirm.value = false
  pendingRunJob.value = null
}

function openJob(jobName: string) {
  void router.push(`/maintenance/${jobName}`)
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
        <BlockedBtn :reason="t('maintenance.page.newJobBlocked')">
          <button
            class="act-btn secondary"
            aria-disabled="true"
          >
            <Plus :size="15" />
            {{ t('maintenance.action.newJob') }}
          </button>
        </BlockedBtn>
      </div>
    </div>

    <div
      v-for="group in GROUPS"
      :key="group.type"
      class="card card--overflow card--maint"
    >
      <div class="card-h">
        <span class="ico">
          <component
            :is="group.icon"
            :size="16"
            :stroke-width="1.75"
          />
        </span>
        <!-- eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -->
        <span class="t">{{ t(group.titleKey) }}</span>
      </div>
      <div
        v-if="jobsPending"
        class="maint-empty"
      >
        {{ t('common.loading') }}
      </div>
      <template v-else-if="jobsForType(group.type).length">
        <MaintJobRow
          v-for="job in jobsForType(group.type)"
          :key="job.name"
          :job="job"
          :icon="group.icon"
          @dry-run="openDryRun"
        />
      </template>
      <div
        v-else
        class="maint-empty"
      >
        <component
          :is="group.icon"
          :size="20"
          :stroke-width="1.5"
          class="me-ic"
        />
        <!-- eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -->
        <span class="me-msg">{{ t(`maintenance.group.empty.${group.type}`) }}</span>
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
              <th aria-hidden="true" />
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="run in recentRuns"
              :key="run.runId"
              class="rowlink"
              tabindex="0"
              role="button"
              @click="openJob(run.jobName)"
              @keydown.enter="openJob(run.jobName)"
            >
              <td :data-label="t('maintenance.page.tableHeaders.when')">
                <RelTime :value="run.startedAt" />
              </td>
              <td
                :data-label="t('maintenance.page.tableHeaders.job')"
                class="table-strong"
              >
                {{ run.jobName }}
              </td>
              <td :data-label="t('maintenance.page.tableHeaders.result')">
                <RunOutcome
                  v-if="run.status !== 'running'"
                  :outcome="runStatusToOutcome(run.status)"
                />
                <span
                  v-else
                  class="run-outcome would"
                >{{ t('maintenance.outcome.running') }}</span>
              </td>
              <td
                :data-label="t('maintenance.page.tableHeaders.detail')"
                class="subtle"
              >
                {{ runSummaryLine(run) ?? '—' }}
              </td>
              <td
                :data-label="t('maintenance.page.tableHeaders.duration')"
                class="num mono"
              >
                {{ run.endedAt ? Math.round((new Date(run.endedAt).getTime() - new Date(run.startedAt).getTime()) / 1000) + 's' : '—' }}
              </td>
              <td class="col-jump">
                <router-link
                  :to="{ path: '/activity', query: { runId: run.runId } }"
                  class="iconact"
                  :aria-label="t('common.action.viewInActivity')"
                  @click.stop
                  @keydown.enter.stop
                >
                  <ArrowUpRight :size="14" />
                </router-link>
              </td>
            </tr>
            <tr v-if="!recentRuns.length">
              <td
                colspan="6"
                class="empty-cell"
              >
                {{ t('maintenance.page.noRuns') }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <DryRunSheet
      :open="!!dryRunJob"
      :job="dryRunJob"
      @close="closeDryRun"
      @run-now="runNowFromSheet"
    />

    <ConfirmDangerDialog
      v-if="pendingRunJob"
      :open="showRunConfirm"
      :danger="pendingRunJob.type === 'prune'"
      :title="t('maintenance.dialog.runTitle', { name: pendingRunJob.name })"
      :description="pendingRunJob.type === 'prune' ? t('maintenance.dialog.runPruneDescription') : t('maintenance.dialog.runDescription', { name: pendingRunJob.name })"
      :confirm-label="t('maintenance.action.runNow')"
      :what-will-happen="pendingRunJob.type === 'prune' ? [
        { kind: 'destructive', text: t('dialogs.confirm.whatWillHappen.jobRunPrune.objectsDeleted') },
        { kind: 'info', text: t('dialogs.confirm.whatWillHappen.jobRunPrune.neverTouches') },
        { kind: 'info', text: t('dialogs.confirm.whatWillHappen.jobRunPrune.auditRecorded') },
      ] : null"
      :opt-in-label="pendingRunJob.type === 'prune' && isAdmin ? t('maintenance.dialog.protectOverrideOptInLabel') : undefined"
      :opt-in-description="pendingRunJob.type === 'prune' && isAdmin ? t('maintenance.dialog.protectOverrideOptInDescription') : undefined"
      @confirm="confirmRun"
      @cancel="cancelRunConfirm"
    />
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

.card {
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
}

.card-h {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  padding: var(--space-3) var(--space-4);
  border-bottom: 1px solid var(--border-subtle);
}

.card-h .ico {
  color: var(--fg-subtle);
  display: flex;
}

.card-h .t {
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  flex: 1;
}

.tz-badge {
  font-size: var(--text-micro);
  color: var(--fg-faint);
  text-transform: uppercase;
}

.right {
  margin-left: auto;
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

.act-btn[aria-disabled="true"] {
  opacity: 0.4;
  cursor: not-allowed;
}

.maint-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-6) var(--space-4);
  color: var(--fg-muted);
  font-size: var(--text-sm);
}

.me-ic {
  color: var(--fg-faint);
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

.num {
  text-align: right;
  font-variant-numeric: tabular-nums;
}

.col-jump {
  width: 32px;
}

.run-outcome {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  font-size: var(--text-caption);
  font-weight: var(--weight-medium);
}

.run-outcome.would {
  color: var(--info-fg);
}

.empty-cell {
  text-align: center;
  color: var(--fg-muted);
  padding: var(--space-6) !important;
}
</style>
