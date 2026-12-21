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
import { ChevronRight, FlaskConical, Play, Loader2, CheckCircle, WifiOff } from '@lucide/vue'
import type { Job } from '@/api/maintenance'
import { useSession } from '@/composables/useSession'
import { useJobRun } from '@/composables/useJobRun'
import { describeCron } from '@/lib/cron'
import { runStatusToOutcome, runSummaryLine, unreachableTargetNodes, allTargetNodesUnreachable, jobNeedsConfirm } from '@/lib/maintenanceOutcome'
import { joinNames } from '@/lib/punctuation'
import BlockedBtn from '@/components/BlockedBtn.vue'
import { Button } from '@/components/ui/button'
import RunJobDialog from '@/components/maintenance/RunJobDialog.vue'
import RelTime from '@/components/RelTime.vue'
import LocalStamp from '@/components/LocalStamp.vue'
import RunOutcome from './RunOutcome.vue'

const props = defineProps<{
  job: Job
  icon: Component
}>()

const emit = defineEmits<{ dryRun: [job: Job] }>()

const router = useRouter()
const { t, locale } = useI18n()
const { isAdmin } = useSession()
const { runJobNow } = useJobRun()

const showRunConfirm = ref(false)
type RunPhase = 'idle' | 'running' | 'done'
const runPhase = ref<RunPhase>('idle')

const scheduleLine = computed(() => describeCron(t, locale.value, props.job.schedule, props.job.timezone))

const nextRunLabel = computed(() => {
  if (!props.job.enabled) return t('maintenance.row.paused')
  return props.job.nextRun ?? null
})

const runReason = computed(() => (isAdmin.value ? undefined : t('common.adminRequired')))

const offlineTargets = computed(() => unreachableTargetNodes(props.job))
const allTargetsOffline = computed(() => allTargetNodesUnreachable(props.job))
const offlineTargetsTooltip = computed(() => joinNames(offlineTargets.value.map(n => n.hostname)))
const offlineBlockedReason = computed(() =>
  allTargetsOffline.value ? t('maintenance.row.allTargetsOfflineReason') : undefined,
)
const runBlockedReason = computed(() => runReason.value ?? offlineBlockedReason.value)
// A scan is already non-mutating, so its Dry run is refused whoever asks; otherwise it is refused
// for the same reasons Run now is.
const dryRunBlockedReason = computed(() =>
  props.job.type === 'scan' ? t('maintenance.row.scanDryRunBlocked') : runBlockedReason.value,
)

function openDetail() {
  void router.push(`/maintenance/${props.job.name}`)
}

// A scan changes nothing on a node, so it starts on the click; a refresh or a prune confirms first.
function requestRun() {
  if (jobNeedsConfirm(props.job)) showRunConfirm.value = true
  else void confirmRun(false)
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
      <div class="sc">
        <span class="mono">{{ job.schedule }} · </span>{{ scheduleLine }}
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
      {{ t('maintenance.row.targetsOffline', { count: offlineTargets.length }, offlineTargets.length) }}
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
        <!-- The outcome is its own element, so the space before "last run" has to be written out. -->
        <span class="faint">{{ ' ' }}{{ t('maintenance.row.lastRun') }} <LocalStamp :value="job.lastRun.startedAt" /></span>
        <template v-if="runSummaryLine(t, job.lastRun)">
          <span class="faint"> · </span>{{ runSummaryLine(t, job.lastRun) }}
        </template>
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
      <i18n-t
        v-else-if="nextRunLabel"
        keypath="maintenance.row.nextRun"
        tag="span"
      >
        <template #time>
          <RelTime :value="nextRunLabel" />
        </template>
      </i18n-t>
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
        v-slot="{ describedBy }"
        :reason="runBlockedReason"
        tip-end
      >
        <Button
          size="sm"
          class="maint-act"
          aria-disabled="true"
          :aria-describedby="describedBy"
        >
          <Play
            :size="13"
            aria-hidden="true"
          />
          {{ t('maintenance.action.runNow') }}
        </Button>
      </BlockedBtn>
      <Button
        v-else
        size="sm"
        class="maint-act"
        :disabled="runPhase === 'running'"
        :aria-busy="runPhase === 'running'"
        @click="requestRun"
      >
        <Loader2
          v-if="runPhase === 'running'"
          :size="13"
          class="spin"
          aria-hidden="true"
        />
        <CheckCircle
          v-else-if="runPhase === 'done'"
          :size="13"
          aria-hidden="true"
        />
        <Play
          v-else
          :size="13"
          aria-hidden="true"
        />
        <span v-if="runPhase === 'running'">{{ t('common.running') }}</span>
        <span v-else-if="runPhase === 'done'">{{ t('common.done') }}</span>
        <span v-else>{{ t('maintenance.action.runNow') }}</span>
      </Button>

      <BlockedBtn
        v-if="dryRunBlockedReason"
        v-slot="{ describedBy }"
        :reason="dryRunBlockedReason"
        tip-end
      >
        <Button
          variant="secondary"
          size="sm"
          class="maint-act"
          aria-disabled="true"
          :aria-describedby="describedBy"
        >
          <FlaskConical
            :size="13"
            aria-hidden="true"
          />
          {{ t('maintenance.action.dryRun') }}
        </Button>
      </BlockedBtn>
      <Button
        v-else
        variant="secondary"
        size="sm"
        class="maint-act"
        @click="emit('dryRun', job)"
      >
        <FlaskConical
          :size="13"
          aria-hidden="true"
        />
        {{ t('maintenance.action.dryRun') }}
      </Button>
      <ChevronRight
        :size="15"
        class="m-chev"
        aria-hidden="true"
      />
    </div>
  </div>

  <RunJobDialog
    :open="showRunConfirm"
    :job="job"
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
  /* Tightens with density like every other row: 14px comfortable, 10px compact. */
  padding: calc(var(--density-cell-padding-y) + var(--space-0-5)) var(--space-4);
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
  width: var(--modal-icon);
  height: var(--modal-icon);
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

.spin {
  animation: spin 1s linear infinite;
}

@keyframes spin {
  to { transform: rotate(360deg); }
}

/* Run now and Dry run are small buttons; on a phone each is a 44 px tap target (viewports.md). */
@media (max-width: 768px) {
  .maint-act {
    min-height: 44px;
  }
}
</style>
