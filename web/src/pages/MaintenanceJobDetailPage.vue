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
import { useDocumentTitle } from '@/router/documentTitle'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import {
  Trash2,
  Play,
  Loader2,
  CheckCircle,
  Search,
  Power,
  PenLine,
  Copy,
  History,
  Server,
} from '@lucide/vue'
import { maintenanceKeys, listJobs, listMaintenanceRuns, getMaintenanceRun, type Job } from '@/api/maintenance'
import { useSession } from '@/composables/useSession'
import { useJobRun } from '@/composables/useJobRun'
import { useJobSignals } from '@/composables/useJobSignals'
import { allTargetNodesUnreachable } from '@/lib/maintenanceOutcome'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import DetailActionBar from '@/components/detail/DetailActionBar.vue'
import DetailBackBtn from '@/components/detail/DetailBackBtn.vue'
import DetailMissing from '@/components/detail/DetailMissing.vue'
import Section from '@/components/detail/Section.vue'
import Signal from '@/components/detail/Signal.vue'
import BlockedBtn from '@/components/BlockedBtn.vue'
import Pager from '@/components/Pager.vue'
import DryRunSheet from '@/components/maintenance/DryRunSheet.vue'
import JobSubstatus from '@/components/maintenance/JobSubstatus.vue'
import JobScopeSection from '@/components/maintenance/JobScopeSection.vue'
import JobScheduleSection from '@/components/maintenance/JobScheduleSection.vue'
import JobLastRunSection from '@/components/maintenance/JobLastRunSection.vue'
import RunHistoryTable from '@/components/maintenance/RunHistoryTable.vue'
import DropdownMenu from '@/components/ui/dropdown-menu/DropdownMenu.vue'
import DetailMoreBtn from '@/components/detail/DetailMoreBtn.vue'
import DropdownMenuContent from '@/components/ui/dropdown-menu/DropdownMenuContent.vue'
import DropdownMenuItem from '@/components/ui/dropdown-menu/DropdownMenuItem.vue'
import RunJobDialog from '@/components/maintenance/RunJobDialog.vue'
import { useDeepLinkActions } from '@/composables/useDeepLinkActions'
import { useCopyId } from '@/composables/useCopyId'

const HISTORY_PAGE_SIZE = 3

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const copyId = useCopyId()
const { isAdmin } = useSession()
const { runJobNow } = useJobRun()
const { watchQueryAction } = useDeepLinkActions()

const jobName = computed(() => route.params['jobName'] as string)

const { data: jobsData, isPending: jobsPending, isError: jobsErrored } = useQuery({
  queryKey: maintenanceKeys.jobs(),
  queryFn: ({ signal }) => listJobs(signal),
})

const job = computed<Job | undefined>(() => jobsData.value?.items.find(j => j.name === jobName.value))
useDocumentTitle(() => job.value?.name)
// A job the list does not hold is not found; a list that could not be read says nothing either way.
const missing = computed(() => (jobsErrored.value && !jobsData.value ? 'failed' : 'notFound'))

// Full report for the job's last run (list-level Job.lastRun never includes per-target detail).
const { data: lastRunFull, isPending: lastRunPending } = useQuery({
  queryKey: computed(() => maintenanceKeys.run(job.value?.lastRun?.runId ?? '')),
  queryFn: ({ signal }) => getMaintenanceRun(job.value!.lastRun!.runId, signal),
  enabled: computed(() => !!job.value?.lastRun),
})

const historyOffset = ref(0)
const { data: historyData } = useQuery({
  queryKey: computed(() => maintenanceKeys.runs({ jobName: jobName.value, limit: HISTORY_PAGE_SIZE, offset: historyOffset.value })),
  queryFn: ({ signal }) => listMaintenanceRuns({ jobName: jobName.value, limit: HISTORY_PAGE_SIZE, offset: historyOffset.value }, signal),
  enabled: computed(() => !!jobName.value),
})

const historyRuns = computed(() => historyData.value?.items ?? [])
const historyTotal = computed(() => historyData.value?.total ?? 0)

function historyPrev() {
  historyOffset.value = Math.max(0, historyOffset.value - HISTORY_PAGE_SIZE)
}
function historyNext() {
  if (historyOffset.value + HISTORY_PAGE_SIZE < historyTotal.value) historyOffset.value += HISTORY_PAGE_SIZE
}

// ?runId= deep-links a specific run (e.g. from a notifier link or an Activity row jump —
// maintenance.md §10.7). It may not be on the history table's current page, so it's fetched on
// its own and pinned into the table if missing.
const focusRunId = computed(() => {
  const raw = route.query['runId']
  return typeof raw === 'string' ? raw : undefined
})

const { data: focusRun, isPending: focusRunPending, isError: focusRunError } = useQuery({
  queryKey: computed(() => maintenanceKeys.run(focusRunId.value ?? '')),
  queryFn: ({ signal }) => getMaintenanceRun(focusRunId.value!, signal),
  enabled: computed(() => !!focusRunId.value),
})

const focusRunMismatch = computed(() => !!focusRun.value && focusRun.value.jobName !== jobName.value)
const focusRunNotFound = computed(() => !!focusRunId.value && (focusRunError.value || focusRunMismatch.value))

const pinnedRun = computed(() => {
  if (!focusRun.value || focusRunMismatch.value) return null
  return historyRuns.value.some(r => r.runId === focusRun.value!.runId) ? null : focusRun.value
})

const displayRuns = computed(() => (pinnedRun.value ? [pinnedRun.value, ...historyRuns.value] : historyRuns.value))

const signals = useJobSignals(job, lastRunFull)

// Run now / dry run / admin gating
const runReason = computed(() => (isAdmin.value ? undefined : t('maintenance.row.adminOnly')))
const allJobTargetsOffline = computed(() => allTargetNodesUnreachable(job.value))
const offlineBlockedReason = computed(() =>
  allJobTargetsOffline.value ? t('maintenance.row.allTargetsOfflineReason') : undefined,
)
const runBlockedReason = computed(() => runReason.value ?? offlineBlockedReason.value)
type RunPhase = 'idle' | 'running' | 'done'
const runPhase = ref<RunPhase>('idle')
const showRunConfirm = ref(false)
const showDryRun = ref(false)

// Command palette deep link (?confirm=run|dryrun) — opens the same confirmation
// surface as the action bar buttons, never executes directly (command-search.md).
function parseConfirmAction(raw: string): 'run' | 'dryrun' | null {
  if (raw === 'run') return 'run'
  if (raw === 'dryrun' && job.value?.type !== 'scan') return 'dryrun'
  return null
}

watchQueryAction('confirm', parseConfirmAction, () => !!job.value && isAdmin.value, (action) => {
  // Mirrors the action bar's own gating (runBlockedReason) — a deep link must never open a
  // confirmation the bar itself would show as BlockedBtn (admin-only or all-targets-offline).
  if (runBlockedReason.value) return
  if (action === 'run') showRunConfirm.value = true
  if (action === 'dryrun') showDryRun.value = true
})

function requestRun() {
  showRunConfirm.value = true
}

async function performRun(target: Job, override: boolean) {
  runPhase.value = 'running'
  try {
    await runJobNow(target.name, { override })
    runPhase.value = 'done'
    setTimeout(() => { runPhase.value = 'idle' }, 3000)
  } catch {
    runPhase.value = 'idle'
  }
}

async function confirmRun(optIn: boolean) {
  showRunConfirm.value = false
  if (job.value) await performRun(job.value, optIn)
}

// DryRunSheet's "Run now…" must land on the same confirmation as the action bar's Run now
// button, not execute directly — it previews are not a substitute for confirming a real run
// (and this is what makes the override toggle reachable from the sheet too).
function runNowFromSheet() {
  showDryRun.value = false
  showRunConfirm.value = true
}

async function handleCopyId() {
  if (!job.value) return
  await copyId(job.value.name, t('maintenance.detail.toast.idCopied'))
}

function goBack() {
  void router.push('/maintenance')
}
</script>

<template>
  <div class="detail-page">
    <div class="detail-band">
      <DetailBackBtn
        class="back-btn"
        :label="t('maintenance.detail.back')"
        @click="goBack"
      />
      <div class="detail-head">
        <div
          v-if="job"
          class="dh-main"
        >
          <h1>
            {{ job.name }}
            <!-- eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -->
            <span class="typechip lg">{{ t(`maintenance.type.${job.type}`) }}</span>
          </h1>
          <JobSubstatus :job="job" />
        </div>
        <div
          v-else-if="jobsPending"
          class="title-skel"
        />

        <DetailActionBar
          v-if="job"
          :label="t('maintenance.detail.actionsAriaLabel', { name: job.name })"
        >
          <ActionBtn
            v-if="runBlockedReason"
            :icon="Play"
            :label="t('maintenance.action.runNow')"
            primary
            disabled
            :reason="runBlockedReason"
          />
          <ActionBtn
            v-else
            :icon="runPhase === 'running' ? Loader2 : runPhase === 'done' ? CheckCircle : Play"
            :label="runPhase === 'running' ? t('common.running') : runPhase === 'done' ? t('common.done') : t('maintenance.action.runNow')"
            primary
            :disabled="runPhase === 'running'"
            @click="requestRun"
          />

          <!-- Repeated as the action the mobile bar keeps visible. Dry run and not Run now: a dry
               run predicts and changes nothing, which is the property a button pinned above the
               thumb needs, while Run now dispatches to every target this job has. -->
          <template #primary>
            <ActionBtn
              v-if="job.type === 'scan'"
              :icon="Search"
              :label="t('maintenance.action.dryRun')"
              disabled
              :reason="t('maintenance.row.scanDryRunBlocked')"
            />
            <ActionBtn
              v-else-if="runBlockedReason"
              :icon="Search"
              :label="t('maintenance.action.dryRun')"
              disabled
              :reason="runBlockedReason"
            />
            <ActionBtn
              v-else
              :icon="Search"
              :label="t('maintenance.action.dryRun')"
              @click="showDryRun = true"
            />
          </template>

          <span class="detail-actionbar__wide-copy">
            <ActionBtn
              v-if="job.type === 'scan'"
              :icon="Search"
              :label="t('maintenance.action.dryRun')"
              disabled
              :reason="t('maintenance.row.scanDryRunBlocked')"
            />
            <ActionBtn
              v-else-if="runBlockedReason"
              :icon="Search"
              :label="t('maintenance.action.dryRun')"
              disabled
              :reason="runBlockedReason"
            />
            <ActionBtn
              v-else
              :icon="Search"
              :label="t('maintenance.action.dryRun')"
              @click="showDryRun = true"
            />
          </span>

          <ActionBtn
            :icon="Power"
            :label="job.enabled ? t('maintenance.detail.action.disable') : t('maintenance.detail.action.enable')"
            disabled
            :reason="t('maintenance.detail.fileManagedReason')"
          />
          <ActionBtn
            :icon="PenLine"
            :label="t('maintenance.detail.action.editSchedule')"
            disabled
            :reason="t('maintenance.detail.fileManagedReason')"
          />

          <DropdownMenu>
            <DetailMoreBtn :label="t('maintenance.detail.action.moreActions', { name: job.name })" />
            <DropdownMenuContent>
              <DropdownMenuItem @click="handleCopyId">
                <Copy :size="15" /> {{ t('maintenance.detail.action.copyId') }}
              </DropdownMenuItem>
              <BlockedBtn
                v-slot="{ describedBy }"
                :reason="t('maintenance.detail.fileManagedReason')"
                tip-end
              >
                <DropdownMenuItem
                  class="item-danger"
                  disabled
                  :aria-describedby="describedBy"
                >
                  <Trash2 :size="15" /> {{ t('maintenance.detail.action.delete') }}
                </DropdownMenuItem>
              </BlockedBtn>
            </DropdownMenuContent>
          </DropdownMenu>
        </DetailActionBar>
      </div>
    </div>

    <div
      v-if="jobsPending"
      class="skel-page"
    />

    <template v-else-if="job">
      <div
        v-if="signals.length"
        class="signal-stack"
      >
        <Signal
          v-for="(sig, i) in signals"
          :key="i"
          :variant="sig.variant"
          :title="sig.title"
        >
          {{ sig.body }}
          <template
            v-if="sig.actionTo"
            #action
          >
            <ActionBtn
              :icon="Server"
              :label="sig.actionLabel ?? ''"
              @click="router.push(sig.actionTo)"
            />
          </template>
        </Signal>
      </div>

      <div class="wd-grid">
        <div class="col-8">
          <JobScopeSection :job="job" />
        </div>

        <div class="col-4">
          <JobScheduleSection :job="job" />
        </div>

        <div class="col-12">
          <JobLastRunSection
            :job="job"
            :run="lastRunFull"
            :pending="lastRunPending"
          />
        </div>

        <div class="col-12">
          <Section
            :title="t('maintenance.detail.sections.runHistory')"
            :count="historyTotal"
            :pad="false"
          >
            <template #icon>
              <History :size="16" />
            </template>
            <p
              v-if="focusRunNotFound && !focusRunPending"
              class="run-not-found-note"
            >
              {{ t('maintenance.detail.runNotFound', { runId: focusRunId }) }}
            </p>
            <RunHistoryTable
              :runs="displayRuns"
              :focus-run-id="focusRunId"
              :pinned-run-id="pinnedRun?.runId"
            />
            <Pager
              mode="table"
              :from="historyTotal ? historyOffset + 1 : 0"
              :to="Math.min(historyOffset + HISTORY_PAGE_SIZE, historyTotal)"
              :total="historyTotal"
              :has-prev="historyOffset > 0"
              :has-next="historyOffset + HISTORY_PAGE_SIZE < historyTotal"
              @prev="historyPrev"
              @next="historyNext"
            />
          </Section>
        </div>
      </div>
    </template>

    <DetailMissing
      v-else
      :heading="missing === 'failed' ? t('maintenance.detail.missing.failed.heading') : t('maintenance.detail.missing.notFound.heading')"
      :body="missing === 'failed' ? t('maintenance.detail.missing.failed.body') : t('maintenance.detail.missing.notFound.body')"
      :cta-label="t('maintenance.detail.missing.cta')"
      cta-to="/maintenance"
    />
  </div>

  <DryRunSheet
    :open="showDryRun && !!job"
    :job="job ?? null"
    @close="showDryRun = false"
    @run-now="runNowFromSheet"
  />

  <RunJobDialog
    v-if="job"
    :open="showRunConfirm"
    :job="job"
    @confirm="confirmRun"
    @cancel="showRunConfirm = false"
  />
</template>

<style scoped>
.back-btn {
  margin-bottom: var(--space-2);
}

.title-skel {
  height: 32px;
  width: 240px;
  background: var(--surface-3);
  border-radius: var(--radius-md);
}

.skel-page {
  height: 200px;
  background: var(--surface-2);
  border-radius: var(--radius-lg);
}

.typechip {
  display: inline-flex;
  align-items: center;
  font-family: var(--font-cond);
  font-size: var(--text-micro);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  color: var(--fg-subtle);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-full);
  padding: 2px var(--space-2);
  margin-left: var(--space-2);
  vertical-align: middle;
}

.item-danger {
  color: var(--danger-fg);
}

.item-danger:hover {
  background: var(--danger-bg);
}

.run-not-found-note {
  margin: 0;
  padding: var(--space-3) var(--space-4);
  font-size: var(--text-sm);
  color: var(--fg-muted);
  border-bottom: 1px solid var(--border-subtle);
}
</style>
