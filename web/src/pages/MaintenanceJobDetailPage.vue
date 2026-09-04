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
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import {
  ChevronLeft,
  GitCompare,
  ScanSearch,
  Trash2,
  Play,
  Loader2,
  CheckCircle,
  Search,
  Power,
  PenLine,
  Copy,
  Clock,
  Layers,
  History,
} from '@lucide/vue'
import { maintenanceKeys, listJobs, listMaintenanceRuns, getMaintenanceRun, type Job } from '@/api/maintenance'
import { useToast } from '@/composables/useToast'
import { useSession } from '@/composables/useSession'
import { useJobRun } from '@/composables/useJobRun'
import { describeCron } from '@/lib/cron'
import {
  runStatusToOutcome,
  hasOfflineTarget,
  hasRegistryAuthFailure,
  unreachableTargetNodes,
  allTargetNodesUnreachable,
} from '@/lib/maintenanceOutcome'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import DetailActionBar from '@/components/detail/DetailActionBar.vue'
import Section from '@/components/detail/Section.vue'
import KV from '@/components/detail/KV.vue'
import Signal from '@/components/detail/Signal.vue'
import BlockedBtn from '@/components/BlockedBtn.vue'
import Pager from '@/components/Pager.vue'
import RelTime from '@/components/RelTime.vue'
import DryRunSheet from '@/components/maintenance/DryRunSheet.vue'
import RunOutcome from '@/components/maintenance/RunOutcome.vue'
import TargetResultsTable from '@/components/maintenance/TargetResultsTable.vue'
import RunHistoryTable from '@/components/maintenance/RunHistoryTable.vue'
import DropdownMenu from '@/components/ui/dropdown-menu/DropdownMenu.vue'
import DropdownMenuTrigger from '@/components/ui/dropdown-menu/DropdownMenuTrigger.vue'
import DropdownMenuContent from '@/components/ui/dropdown-menu/DropdownMenuContent.vue'
import DropdownMenuItem from '@/components/ui/dropdown-menu/DropdownMenuItem.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import { useConfirmDeepLink } from '@/composables/useConfirmDeepLink'

const HISTORY_PAGE_SIZE = 3

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const toast = useToast()
const { isAdmin } = useSession()
const { runJobNow } = useJobRun()
const { watchQueryAction } = useConfirmDeepLink()

const jobName = computed(() => route.params['jobName'] as string)

const { data: jobsData, isPending: jobsPending } = useQuery({
  queryKey: maintenanceKeys.jobs(),
  queryFn: ({ signal }) => listJobs(signal),
})

const job = computed<Job | undefined>(() => jobsData.value?.items.find(j => j.name === jobName.value))

const TYPE_ICON = { digest_refresh: GitCompare, scan: ScanSearch, prune: Trash2 } as const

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

// Signals — most urgent first.
// fallow-ignore-next-line complexity
const signals = computed(() => {
  const list: Array<{
    variant: 'danger' | 'warn' | 'info'
    title: string
    body: string
    actionTo?: string
    actionLabel?: string
  }> = []
  if (!job.value) return list
  if (lastRunFull.value?.status === 'failed') {
    list.push({ variant: 'danger', title: t('maintenance.detail.signals.lastRunFailed.title'), body: t('maintenance.detail.signals.lastRunFailed.body') })
  }
  if (hasRegistryAuthFailure(lastRunFull.value?.targets)) {
    list.push({ variant: 'danger', title: t('maintenance.detail.signals.registryAuthFailing.title'), body: t('maintenance.detail.signals.registryAuthFailing.body') })
  }
  // Live signal, distinct from the retrospective one below: this reads the job's *current*
  // target set (job.targetNodes), not the last run's per-target detail strings, so it reflects
  // an agent that went offline since the last run too.
  if (offlineJobTargets.value.length) {
    const hostnames = offlineJobTargets.value.map(n => n.hostname).join(', ')
    list.push({
      variant: 'warn',
      title: t('maintenance.detail.signals.targetNodeUnreachable.title'),
      body: t('maintenance.detail.signals.targetNodeUnreachable.body', { hosts: hostnames }),
      // Only when there is a node page to send them to: a Compose workload on a plain Docker host
      // has no Swarm node, and a link built from its agent ID would resolve to nothing.
      actionTo: offlineJobTargets.value.length === 1 && offlineJobTargets.value[0]!.nodeId
        ? `/nodes/${offlineJobTargets.value[0]!.nodeId}`
        : undefined,
      actionLabel: t('maintenance.detail.signals.targetNodeUnreachable.viewNode'),
    })
  }
  if (hasOfflineTarget(lastRunFull.value?.targets)) {
    list.push({ variant: 'warn', title: t('maintenance.detail.signals.nodeUnreachable.title'), body: t('maintenance.detail.signals.nodeUnreachable.body') })
  }
  if (!job.value.enabled) {
    list.push({ variant: 'info', title: t('maintenance.detail.signals.jobDisabled.title'), body: t('maintenance.detail.signals.jobDisabled.body') })
  }
  return list
})

const scheduleLine = computed(() => (job.value ? describeCron(job.value.schedule) : ''))

// Policy keys shown in the config file's own spelling (snake_case), not the camelCase JSON
// field name — operators read these against maintenance.yaml, not the API response.
const POLICY_BOOL_KEYS = [
  ['containers', 'containers'],
  ['networks', 'networks'],
  ['images', 'images'],
  ['buildCache', 'build_cache'],
  ['allImages', 'all_images'],
  ['volumes', 'volumes'],
] as const

// fallow-ignore-next-line complexity
function prunePolicyRows(policy: Job['prunePolicy']) {
  if (!policy) return []
  const rows: { k: string; v: string; mono: boolean }[] = [
    {
      k: t('maintenance.detail.policy.until.label'),
      v: policy.until
        ? `until=${policy.until} — ${t('maintenance.detail.policy.until.onGloss', { value: policy.until })}`
        : `until=— — ${t('maintenance.detail.policy.until.offGloss')}`,
      mono: true,
    },
  ]
  for (const [field, configKey] of POLICY_BOOL_KEYS) {
    const value = policy[field]
    // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
    const label = t(`maintenance.detail.policy.${field}.label`)
    // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
    const gloss = t(`maintenance.detail.policy.${field}.${value ? 'onGloss' : 'offGloss'}`)
    rows.push({ k: label, v: `${configKey}=${value} — ${gloss}`, mono: true })
  }
  return rows
}

const scopeRows = computed(() => {
  if (!job.value) return []
  const rows = [
    // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
    { k: t('maintenance.detail.fields.type'), v: t(`maintenance.type.${job.value.type}`) },
    { k: t('maintenance.detail.fields.source'), v: t('maintenance.detail.fields.sourceFile'), mono: true },
  ]
  if (job.value.type === 'prune') {
    rows.push(...prunePolicyRows(job.value.prunePolicy))
    rows.push({ k: t('maintenance.detail.fields.neverTouched'), v: t('maintenance.detail.fields.neverTouchedValue'), mono: false })
  }
  return rows
})

const scheduleRows = computed(() => {
  if (!job.value) return []
  return [
    { k: t('maintenance.detail.fields.cadence'), v: scheduleLine.value },
    { k: t('maintenance.detail.fields.cron'), v: job.value.schedule, mono: true },
    { k: t('maintenance.detail.fields.nextRun'), v: job.value.enabled ? (job.value.nextRun ?? '—') : t('maintenance.row.paused'), mono: true },
    { k: t('maintenance.detail.fields.overlap'), v: t('maintenance.detail.fields.overlapValue') },
    { k: t('maintenance.detail.fields.configSource'), v: t('maintenance.detail.fields.sourceFile') },
  ]
})

// Run now / dry run / admin gating
const runReason = computed(() => (isAdmin.value ? undefined : t('maintenance.row.adminOnly')))
const offlineJobTargets = computed(() => unreachableTargetNodes(job.value?.targetNodes))
const allJobTargetsOffline = computed(() => allTargetNodesUnreachable(job.value?.targetNodes))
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
  await navigator.clipboard.writeText(job.value.name)
  toast.success(t('maintenance.detail.toast.idCopied'))
}

function goBack() {
  void router.push('/maintenance')
}
</script>

<template>
  <div class="detail-page">
    <div class="detail-band">
      <button
        class="back-btn"
        @click="goBack"
      >
        <ChevronLeft :size="15" /> {{ t('maintenance.detail.back') }}
      </button>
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
          <div class="wl-substatus">
            <span
              class="pill"
              :class="job.enabled ? 'ok' : 'neutral'"
            >
              {{ job.enabled ? t('maintenance.row.enabled') : t('maintenance.row.disabled') }}
            </span>
            <span class="sep">·</span>
            <span class="mono">{{ job.schedule }}</span>
            <template v-if="job.lastRun">
              <span class="sep">·</span>
              <RunOutcome
                v-if="job.lastRun.status !== 'running'"
                :outcome="runStatusToOutcome(job.lastRun.status)"
              />
              <span
                v-else
                class="run-outcome would"
              >{{ t('maintenance.outcome.running') }}</span>
              <RelTime :value="job.lastRun.startedAt" />
            </template>
          </div>
        </div>
        <div
          v-else-if="jobsPending"
          class="title-skel"
        />

        <DetailActionBar
          v-if="job"
          :label="t('maintenance.detail.actionsAriaLabel', { name: job.name })"
        >
          <BlockedBtn
            v-if="runBlockedReason"
            :reason="runBlockedReason"
          >
            <ActionBtn
              :icon="Play"
              :label="t('maintenance.action.runNow')"
              primary
              disabled
            />
          </BlockedBtn>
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
            <BlockedBtn
              v-if="job.type === 'scan'"
              :reason="t('maintenance.row.scanDryRunBlocked')"
            >
              <ActionBtn
                :icon="Search"
                :label="t('maintenance.action.dryRun')"
                disabled
              />
            </BlockedBtn>
            <BlockedBtn
              v-else-if="runBlockedReason"
              :reason="runBlockedReason"
            >
              <ActionBtn
                :icon="Search"
                :label="t('maintenance.action.dryRun')"
                disabled
              />
            </BlockedBtn>
            <ActionBtn
              v-else
              :icon="Search"
              :label="t('maintenance.action.dryRun')"
              @click="showDryRun = true"
            />
          </template>

          <span class="detail-actionbar__wide-copy">
            <BlockedBtn
              v-if="job.type === 'scan'"
              :reason="t('maintenance.row.scanDryRunBlocked')"
            >
              <ActionBtn
                :icon="Search"
                :label="t('maintenance.action.dryRun')"
                disabled
              />
            </BlockedBtn>
            <BlockedBtn
              v-else-if="runBlockedReason"
              :reason="runBlockedReason"
            >
              <ActionBtn
                :icon="Search"
                :label="t('maintenance.action.dryRun')"
                disabled
              />
            </BlockedBtn>
            <ActionBtn
              v-else
              :icon="Search"
              :label="t('maintenance.action.dryRun')"
              @click="showDryRun = true"
            />
          </span>

          <BlockedBtn :reason="t('maintenance.detail.fileManagedReason')">
            <ActionBtn
              :icon="Power"
              :label="job.enabled ? t('maintenance.detail.action.disable') : t('maintenance.detail.action.enable')"
              disabled
            />
          </BlockedBtn>
          <BlockedBtn :reason="t('maintenance.detail.fileManagedReason')">
            <ActionBtn
              :icon="PenLine"
              :label="t('maintenance.detail.action.editSchedule')"
              disabled
            />
          </BlockedBtn>

          <DropdownMenu>
            <DropdownMenuTrigger as-child>
              <button
                class="btn secondary icon"
                :aria-label="t('maintenance.detail.action.moreActions')"
              >
                <!-- eslint-disable-next-line @intlify/vue-i18n/no-raw-text -->
                <span class="more-glyph">···</span>
              </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent>
              <DropdownMenuItem @click="handleCopyId">
                <Copy :size="15" /> {{ t('maintenance.detail.action.copyId') }}
              </DropdownMenuItem>
              <BlockedBtn
                :reason="t('maintenance.detail.fileManagedReason')"
                tip-end
              >
                <DropdownMenuItem
                  class="item-danger"
                  disabled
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
            <router-link
              :to="sig.actionTo"
              class="view-audit-link"
            >
              {{ sig.actionLabel }}
            </router-link>
          </template>
        </Signal>
      </div>

      <div class="wd-grid">
        <div class="col-8">
          <Section :title="t('maintenance.detail.sections.scope')">
            <template #icon>
              <Layers :size="16" />
            </template>
            <KV :rows="scopeRows" />
            <p class="scope-note">
              <!-- eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -->
              {{ t(`maintenance.detail.scopeNote.${job.type}`) }}
            </p>
          </Section>
        </div>

        <div class="col-4">
          <Section :title="t('maintenance.detail.sections.schedule')">
            <template #icon>
              <Clock :size="16" />
            </template>
            <KV :rows="scheduleRows" />
          </Section>
        </div>

        <div class="col-12">
          <Section :title="t('maintenance.detail.sections.lastRunOutcome')">
            <template #icon>
              <component
                :is="TYPE_ICON[job.type]"
                :size="16"
              />
            </template>
            <template #right>
              <router-link
                :to="
                  (lastRunFull ?? job.lastRun)
                    ? { path: '/activity', query: { runId: (lastRunFull ?? job.lastRun)!.runId } }
                    : '/activity'
                "
                class="view-audit-link"
              >
                {{ t('maintenance.detail.viewAuditEntries') }}
              </router-link>
            </template>
            <div
              v-if="lastRunPending"
              class="section-loading"
            >
              {{ t('common.loading') }}
            </div>
            <TargetResultsTable
              v-else-if="lastRunFull"
              :rows="lastRunFull.targets ?? []"
            />
            <p
              v-else
              class="scope-note"
            >
              {{ t('maintenance.row.noRunsYet') }}
            </p>
          </Section>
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

    <div
      v-else
      class="not-found"
    >
      {{ t('maintenance.detail.notFound') }}
    </div>
  </div>

  <DryRunSheet
    :open="showDryRun && !!job"
    :job="job ?? null"
    @close="showDryRun = false"
    @run-now="runNowFromSheet"
  />

  <ConfirmDangerDialog
    v-if="job"
    :open="showRunConfirm"
    :danger="job.type === 'prune'"
    :title="t('maintenance.dialog.runTitle', { name: job.name })"
    :description="job.type === 'prune' ? t('maintenance.dialog.runPruneDescription') : t('maintenance.dialog.runDescription', { name: job.name })"
    :confirm-label="t('maintenance.action.runNow')"
    :what-will-happen="job.type === 'prune' ? [
      { kind: 'destructive', text: t('dialogs.confirm.whatWillHappen.jobRunPrune.objectsDeleted') },
      { kind: 'info', text: t('dialogs.confirm.whatWillHappen.jobRunPrune.neverTouches') },
      { kind: 'info', text: t('dialogs.confirm.whatWillHappen.jobRunPrune.auditRecorded') },
    ] : null"
    :opt-in-label="job.type === 'prune' && isAdmin ? t('maintenance.dialog.protectOverrideOptInLabel') : undefined"
    :opt-in-description="job.type === 'prune' && isAdmin ? t('maintenance.dialog.protectOverrideOptInDescription') : undefined"
    @confirm="confirmRun"
    @cancel="showRunConfirm = false"
  />
</template>

<style scoped>
.back-btn {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  font-size: var(--text-sm);
  color: var(--fg-muted);
  background: none;
  border: none;
  padding: 0 0 var(--space-2);
  cursor: pointer;
}

.back-btn:hover {
  color: var(--fg);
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

.wl-substatus {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  flex-wrap: wrap;
  font-size: var(--text-sm);
  color: var(--fg-muted);
  margin-top: var(--space-1);
}

.sep {
  color: var(--fg-faint);
}

.mono {
  font-family: var(--font-mono);
}

.more-glyph {
  font-size: var(--text-xl);
  line-height: 1;
  letter-spacing: var(--space-0-5);
}

.item-danger {
  color: var(--danger-fg);
}

.item-danger:hover {
  background: var(--danger-bg);
}

.scope-note {
  margin-top: var(--space-3);
  font-size: var(--text-caption);
  color: var(--fg-muted);
}

.section-loading {
  padding: var(--space-4);
  color: var(--fg-muted);
  font-size: var(--text-sm);
}

.view-audit-link {
  font-size: var(--text-caption);
  color: var(--action-primary);
  text-decoration: none;
}

.view-audit-link:hover {
  text-decoration: underline;
}

.run-not-found-note {
  margin: 0;
  padding: var(--space-3) var(--space-4);
  font-size: var(--text-sm);
  color: var(--fg-muted);
  border-bottom: 1px solid var(--border-subtle);
}

.run-outcome.would {
  color: var(--info-fg);
}

.not-found {
  padding: var(--space-8);
  text-align: center;
  color: var(--fg-muted);
}
</style>
