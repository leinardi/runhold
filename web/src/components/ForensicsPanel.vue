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
import { XCircle } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { components } from '@/api/types.gen'
import { formatDateTime } from '@/composables/useTimeFormat'
import { NO_VALUE } from '@/lib/statsFormat'
import ConditionBadge from './ConditionBadge.vue'
import RelTime from './RelTime.vue'
import StatusBadge from './StatusBadge.vue'

type ServiceForensics = components['schemas']['ServiceForensics']

const props = defineProps<{
  forensics: ServiceForensics | null
}>()

const { t } = useI18n()

// The backend always returns a ServiceForensics object (declaredRef/resolvedDigest reflect the
// current image regardless of history), so "empty" can't be tested with a null check — it means
// no update was ever recorded: no updateState and no rollback.
const hasUpdateHistory = computed(() =>
  !!props.forensics && (!!props.forensics.updateState || !!props.forensics.rollback))

const rollbackStatus = computed(() => {
  if (props.forensics?.rollback) {
    switch (props.forensics.rollbackPhase) {
      case 'completed': return 'running'
      case 'paused': return 'paused'
      // 'started', or an unrecognized phase: the rollback is actively in progress, which is
      // distinct from paused — collapsing them here duplicated the "Rollback started" text
      // right next to a "Paused" badge.
      default: return 'updating'
    }
  }
  switch (props.forensics?.updateState) {
    case 'updating':
      return 'updating'
    case 'paused':
      return 'update-paused'
    case 'completed':
      return 'complete'
    default:
      return 'updating'
  }
})
</script>

<template>
  <p
    v-if="!forensics || !hasUpdateHistory"
    class="spec-empty"
  >
    {{ t('workloads.detail.forensicsEmpty') }}
  </p>
  <div
    v-else
    class="forensics-panel"
  >
    <div
      v-if="forensics!.rollback"
      class="badge-row"
    >
      <ConditionBadge type="rollback-detected" />
      <span
        v-if="forensics!.rollbackPhase"
        class="typechip lg"
      >
        {{ t('workloads.detail.forensics.rollbackPrefix') }} {{ forensics!.rollbackPhase }}
      </span>
    </div>

    <div class="forensic">
      <span class="k">{{ t('workloads.detail.forensics.requestedRef') }}</span>
      <span class="v mono">{{ forensics!.declaredRef }}</span>

      <span class="k">{{ t('workloads.detail.forensics.resolvedDigest') }}</span>
      <span class="v mono">{{ forensics!.resolvedDigest }}</span>

      <span class="k">{{ t('workloads.detail.forensics.previousSpec') }}</span>
      <span class="v mono faint">{{ forensics!.previousImage || NO_VALUE }}</span>

      <span class="k">{{ t('workloads.detail.forensics.updateState') }}</span>
      <span class="v update-state-cell">
        <StatusBadge :status="rollbackStatus" />
        <span>{{ forensics!.updateState }}</span>
      </span>

      <span class="k">{{ t('workloads.detail.forensics.detail') }}</span>
      <span class="v faint">{{ forensics!.updateMsg }}</span>

      <span class="k">{{ t('workloads.detail.forensics.window') }}</span>
      <span class="v mono faint">{{ t('workloads.detail.forensics.windowValue', { start: formatDateTime(forensics!.lastStart), end: formatDateTime(forensics!.lastEnd) }) }}</span>
    </div>

    <!-- The sequence, not just the last step: the service row holds only its current state, so a
         rollout that went updating → paused → rollback_started → rollback_completed reads as one
         completed rollback everywhere else. Newest first, as the server sends it. -->
    <div
      v-if="forensics!.transitions && forensics!.transitions.length"
      class="transitions"
    >
      <div class="section-label">
        {{ t('workloads.detail.forensics.transitionsTitle') }}
      </div>
      <ol class="transition-list">
        <li
          v-for="(transition, i) in forensics!.transitions"
          :key="i"
          class="transition-row"
        >
          <RelTime
            :value="transition.occurredAt"
            class="faint transition-when"
          />
          <span class="mono transition-state">
            <template v-if="transition.previousState">
              {{ t('workloads.detail.forensics.transitionStep', {
                from: transition.previousState,
                to: transition.state,
              }) }}
            </template>
            <template v-else>{{ transition.state }}</template>
          </span>
          <span
            v-if="transition.message"
            class="faint transition-message"
          >{{ transition.message }}</span>
        </li>
      </ol>
    </div>

    <div
      v-if="forensics!.failures && forensics!.failures.length"
      class="failures"
    >
      <div class="section-label">
        {{ t('workloads.detail.forensics.failuresTitle') }}
      </div>
      <div
        v-for="(failure, i) in forensics!.failures"
        :key="i"
        class="failure-row"
      >
        <XCircle
          :size="15"
          class="failure-icon"
          aria-hidden="true"
        />
        <span class="mono failure-task">{{ failure.task }}</span>
        <span class="nodechip">{{ failure.node }}</span>
        <span class="faint failure-reason">{{ failure.reason }}</span>
      </div>
    </div>

    <div class="scope-note">
      <span class="faint">{{ t('workloads.detail.forensics.scopeNote') }}</span>
    </div>
  </div>
</template>

<style scoped>
.forensics-panel {
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}

.badge-row {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
}

.forensic {
  display: grid;
  grid-template-columns: max-content 1fr;
  gap: var(--space-1-5) var(--space-4);
  align-items: baseline;
}

.forensic .k {
  font-size: var(--text-sm);
  color: var(--fg-muted);
  white-space: nowrap;
}

.forensic .v {
  font-size: var(--text-sm);
  word-break: break-all;
}

.update-state-cell {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2);
}

.transitions {
  display: flex;
  flex-direction: column;
  gap: var(--space-1-5);
}

.transition-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.transition-row {
  display: flex;
  align-items: baseline;
  gap: var(--space-3);
  font-size: var(--text-sm);
  flex-wrap: wrap;
}

.transition-when {
  flex: 0 0 auto;
}

.transition-message {
  flex: 1 1 auto;
  min-width: 0;
}

.failures {
  display: flex;
  flex-direction: column;
  gap: 0;
}

.section-label {
  font-size: var(--text-xs);
  font-family: var(--font-cond);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
  color: var(--fg-muted);
  margin-bottom: var(--space-2);
}

.failure-row {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  padding: var(--space-2) 0;
  border-top: 1px solid var(--border-subtle);
  font-size: var(--text-sm);
}

.failure-row:first-of-type {
  border-top: none;
}

.failure-icon {
  color: var(--danger);
  flex: none;
}

.failure-task {
  flex: none;
}

.failure-reason {
  flex: 1;
  min-width: 0;
}

.scope-note {
  font-size: var(--text-xs);
  border-top: 1px solid var(--border-subtle);
  padding-top: var(--space-3);
}

.faint {
  color: var(--fg-faint);
}

.mono {
  font-family: var(--font-mono);
}

.nodechip {
  display: inline-flex;
  align-items: center;
  height: 18px;
  padding: 0 var(--space-2);
  border-radius: var(--radius-sm);
  background: var(--surface-3);
  border: 1px solid var(--border-subtle);
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  color: var(--fg-muted);
  white-space: nowrap;
}
</style>
