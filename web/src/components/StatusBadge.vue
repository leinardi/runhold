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
import { AlertCircle, ArrowLeftRight, Check, CircleCheck, Loader, Pause, PauseCircle, RotateCw, Square, XCircle, RefreshCw } from '@lucide/vue'
import type { Status } from '@/lib/statusMap'


const props = defineProps<{
  status: Status
}>()

const { t } = useI18n()

// fallow-ignore-next-line complexity
const config = computed(() => {
  switch (props.status) {
    case 'running':
      return { icon: CircleCheck, cls: 'status--ok', label: t('badges.status.running'), pulse: true }
    case 'healthy':
      return { icon: CircleCheck, cls: 'status--ok', label: t('badges.status.healthy'), pulse: false }
    // A finished job is an end state, not health: neutral, as the kit draws it.
    case 'complete':
      return { icon: Check, cls: 'status--muted', label: t('badges.status.complete'), pulse: false }
    case 'restarting':
      return { icon: RotateCw, cls: 'status--warn', label: t('badges.status.restarting'), pulse: false }
    case 'starting':
      return { icon: RotateCw, cls: 'status--warn', label: t('badges.status.starting'), pulse: false }
    case 'paused':
      return { icon: Pause, cls: 'status--muted', label: t('badges.status.paused'), pulse: false }
    case 'update-paused':
      return { icon: PauseCircle, cls: 'status--warn', label: t('badges.status.updatePaused'), pulse: false }
    case 'updating':
      return { icon: RefreshCw, cls: 'status--info', label: t('badges.status.updating'), pulse: false }
    case 'pending':
      return { icon: Loader, cls: 'status--info', label: t('badges.status.pending'), pulse: false }
    case 'failed':
      return { icon: XCircle, cls: 'status--danger', label: t('badges.status.failed'), pulse: false }
    case 'rejected':
      return { icon: XCircle, cls: 'status--danger', label: t('badges.status.rejected'), pulse: false }
    case 'shutdown':
      return { icon: XCircle, cls: 'status--danger', label: t('badges.status.shutdown'), pulse: false }
    case 'exited':
      return { icon: Square, cls: 'status--muted', label: t('badges.status.exited'), pulse: false }
    // Two end states that are not failures: a container someone stopped, and a Swarm task the
    // scheduler shut down to replace. Neutral, like exited.
    case 'stopped':
      return { icon: Square, cls: 'status--muted', label: t('badges.status.stopped'), pulse: false }
    // A replicated service scaled to zero: chosen, not exited (QA-132). Neutral, like exited.
    case 'scaled-down':
      return { icon: Square, cls: 'status--muted', label: t('badges.status.scaledDown'), pulse: false }
    case 'replaced':
      return { icon: ArrowLeftRight, cls: 'status--muted', label: t('badges.status.replaced'), pulse: false }
    default:
      return { icon: AlertCircle, cls: 'status--muted', label: null, pulse: false }
  }
})
</script>

<template>
  <span
    class="status-badge"
    :class="config.cls"
    role="status"
  >
    <component
      :is="config.icon"
      :size="13"
      :stroke-width="1.75"
      class="status-badge__icon"
      :class="{ 'status-badge__icon--pulse': config.pulse }"
      aria-hidden="true"
    />
    <span class="status-badge__label">{{ config.label ?? props.status }}</span>
  </span>
</template>

<style scoped>
.status-badge {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 22px;
  padding: 0 var(--space-2-5) 0 var(--space-2);
  border-radius: var(--radius-full);
  font-family: var(--font-cond);
  font-weight: var(--weight-semibold);
  font-size: var(--text-micro);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
  border: 1px solid transparent;
  white-space: nowrap;
}

.status--ok {
  background: var(--ok-bg);
  border-color: var(--ok-border);
  color: var(--ok-fg);
}

.status--warn {
  background: var(--warn-bg);
  border-color: var(--warn-border);
  color: var(--warn-fg);
}

.status--danger {
  background: var(--danger-bg);
  border-color: var(--danger-border);
  color: var(--danger-fg);
}

.status--info {
  background: var(--info-bg);
  border-color: var(--info-border);
  color: var(--info-fg);
}

.status--muted {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--fg-muted);
}

.status-badge__icon {
  flex-shrink: 0;
}

@keyframes status-pulse {
  0%   { box-shadow: 0 0 0 0   color-mix(in oklch, currentColor 55%, transparent); }
  70%,
  100% { box-shadow: 0 0 0 5px transparent; }
}

.status-badge__icon--pulse {
  border-radius: 50%;
  animation: status-pulse 1.9s var(--ease-out) infinite;
}

@media (prefers-reduced-motion: reduce) {
  .status-badge__icon--pulse {
    animation: none;
  }
}
</style>
