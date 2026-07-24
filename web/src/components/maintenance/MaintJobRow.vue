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
import { ref, computed, type Component } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ChevronRight, Search, Play, Loader2, CheckCircle, WifiOff } from '@lucide/vue'
import type { Job } from '@/api/maintenance'
import { useSession } from '@/composables/useSession'
import { useJobRun } from '@/composables/useJobRun'
import { describeCron } from '@/lib/cron'
import { runStatusToOutcome, runSummaryLine, unreachableTargetNodes, allTargetNodesUnreachable } from '@/lib/maintenanceOutcome'
import BlockedBtn from '@/components/BlockedBtn.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import RelTime from '@/components/RelTime.vue'
import RunOutcome from './RunOutcome.vue'

const props = defineProps<{
  job: Job
  icon: Component
}>()

const emit = defineEmits<{ dryRun: [job: Job] }>()

const router = useRouter()
const { t } = useI18n()
const { isAdmin } = useSession()
const { runJobNow } = useJobRun()

const showRunConfirm = ref(false)
type RunPhase = 'idle' | 'running' | 'done'
const runPhase = ref<RunPhase>('idle')

const scheduleLine = computed(() => describeCron(props.job.schedule))

const nextRunLabel = computed(() => {
  if (!props.job.enabled) return t('maintenance.row.paused')
  return props.job.nextRun ?? null
})

const runReason = computed(() => (isAdmin.value ? undefined : t('maintenance.row.adminOnly')))

const offlineTargets = computed(() => unreachableTargetNodes(props.job.targetNodes))
const allTargetsOffline = computed(() => allTargetNodesUnreachable(props.job.targetNodes))
const offlineTargetsTooltip = computed(() => offlineTargets.value.map(n => n.hostname).join(', '))
const offlineBlockedReason = computed(() =>
  allTargetsOffline.value ? t('maintenance.row.allTargetsOfflineReason') : undefined,
)
const runBlockedReason = computed(() => runReason.value ?? offlineBlockedReason.value)

function openDetail() {
  void router.push(`/maintenance/${props.job.name}`)
}

function requestRun() {
  showRunConfirm.value = true
}

async function confirmRun(optIn: boolean) {
  showRunConfirm.value = false
  runPhase.value = 'running'
  try {
    await runJobNow(props.job.name, { override: optIn })
    runPhase.value = 'done'
    setTimeout(() => { runPhase.value = 'idle' }, 3000)
  } catch {
    runPhase.value = 'idle'
  }
}
</script>

<template>
  <div
    class="maint-row rowlink"
    tabindex="0"
    role="button"
    :aria-label="t('maintenance.row.openAriaLabel', { name: job.name })"
    @click="openDetail"
    @keydown.enter="openDetail"
  >
    <div class="mic">
      <component
        :is="icon"
        :size="17"
        :stroke-width="1.75"
      />
    </div>
    <div class="m-id">
      <div class="nm">
        {{ job.name }}
      </div>
      <div class="sc mono">
        {{ scheduleLine }}
      </div>
    </div>
    <span
      class="pill"
      :class="job.enabled ? 'ok' : 'neutral'"
    >
      {{ job.enabled ? t('maintenance.row.enabled') : t('maintenance.row.disabled') }}
    </span>
    <span
      v-if="offlineTargets.length"
      class="pill warn"
      :title="t('maintenance.row.targetsOfflineTooltip', { hosts: offlineTargetsTooltip })"
    >
      <WifiOff
        :size="11"
        aria-hidden="true"
      />
      {{ t('maintenance.row.targetsOffline', { count: offlineTargets.length }) }}
    </span>
    <div class="res">
      <template v-if="job.lastRun">
        <RunOutcome
          v-if="job.lastRun.status !== 'running'"
          :outcome="runStatusToOutcome(job.lastRun.status)"
        />
        <span
          v-else
          class="run-outcome would"
        >{{ t('maintenance.outcome.running') }}</span>
        <span
          v-if="runSummaryLine(job.lastRun)"
          class="faint"
        > · {{ runSummaryLine(job.lastRun) }}</span>
      </template>
      <span
        v-else
        class="faint"
      >{{ t('maintenance.row.noRunsYet') }}</span>
    </div>
    <div class="next mono">
      <template v-if="!job.enabled">
        {{ t('maintenance.row.paused') }}
      </template>
      <template v-else-if="nextRunLabel">
        <RelTime :value="nextRunLabel" />
      </template>
      <template v-else>
        —
      </template>
    </div>
    <div
      class="qa"
      role="toolbar"
      :aria-label="t('maintenance.row.actionsAriaLabel', { name: job.name })"
      @click.stop
      @keydown.enter.stop
    >
      <BlockedBtn
        v-if="runBlockedReason"
        :reason="runBlockedReason"
      >
        <button
          class="dl-btn dl-btn-primary dl-btn-sm"
          aria-disabled="true"
        >
          <Play
            :size="14"
            aria-hidden="true"
          />
          {{ t('maintenance.action.runNow') }}
        </button>
      </BlockedBtn>
      <button
        v-else
        class="dl-btn dl-btn-primary dl-btn-sm"
        :disabled="runPhase === 'running'"
        :aria-busy="runPhase === 'running'"
        @click="requestRun"
      >
        <Loader2
          v-if="runPhase === 'running'"
          :size="14"
          class="spin"
          aria-hidden="true"
        />
        <CheckCircle
          v-else-if="runPhase === 'done'"
          :size="14"
          aria-hidden="true"
        />
        <Play
          v-else
          :size="14"
          aria-hidden="true"
        />
        <span v-if="runPhase === 'running'">{{ t('common.running') }}</span>
        <span v-else-if="runPhase === 'done'">{{ t('common.done') }}</span>
        <span v-else>{{ t('maintenance.action.runNow') }}</span>
      </button>

      <BlockedBtn
        v-if="job.type === 'scan'"
        :reason="t('maintenance.row.scanDryRunBlocked')"
      >
        <button
          class="iconact"
          aria-disabled="true"
        >
          <Search :size="15" />
        </button>
      </BlockedBtn>
      <BlockedBtn
        v-else-if="runBlockedReason"
        :reason="runBlockedReason"
      >
        <button
          class="iconact"
          aria-disabled="true"
        >
          <Search :size="15" />
        </button>
      </BlockedBtn>
      <button
        v-else
        class="iconact"
        :title="t('maintenance.action.dryRun')"
        :aria-label="t('maintenance.action.dryRunAriaLabel')"
        @click="emit('dryRun', job)"
      >
        <Search :size="15" />
      </button>
      <ChevronRight
        :size="15"
        class="m-chev"
        aria-hidden="true"
      />
    </div>
  </div>

  <ConfirmDangerDialog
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
.maint-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2-5) var(--space-3-5);
  padding: var(--space-3-5) var(--space-4);
  border-bottom: 1px solid var(--border-subtle);
  cursor: pointer;
}

.maint-row:last-child {
  border-bottom: none;
}

.maint-row:hover {
  background: var(--surface-3);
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

.m-id {
  width: 230px;
  flex: none;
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

.faint {
  color: var(--fg-faint);
}

.next {
  font-size: var(--text-caption);
  color: var(--fg-muted);
  white-space: nowrap;
  flex: none;
}

.qa {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: var(--space-1-5);
  flex: none;
}

.m-chev {
  color: var(--fg-faint);
  margin-left: var(--space-1);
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

.spin {
  animation: spin 1s linear infinite;
}

@keyframes spin {
  to { transform: rotate(360deg); }
}
</style>
