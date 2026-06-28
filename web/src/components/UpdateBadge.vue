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
import { AlertCircle, ArrowDownCircle, CheckCircle, Eye, Lock, Pin, ShieldAlert, Tag } from '@lucide/vue'

type UpdateStatus =
  | 'current'
  | 'available'
  | 'update-available'
  | 'pinned'
  | 'semver-pinned'
  | 'monitor'
  | 'auth-failed'
  | 'registry-auth'
  | 'forbidden'
  | 'registry-error'
  | 'manifest-mismatch'

const props = defineProps<{
  updateStatus?: string
  stale?: boolean
  decision?: string
}>()

const { t } = useI18n()

// fallow-ignore-next-line complexity
const config = computed(() => {
  switch (props.updateStatus as UpdateStatus | undefined) {
    case 'current':
      return { icon: CheckCircle, cls: 'update--ok', label: t('badges.update.current.label'), title: t('badges.update.current.title') }
    case 'available':
    case 'update-available':
      return { icon: ArrowDownCircle, cls: 'update--warn', label: t('badges.update.available.label'), title: t('badges.update.available.title') }
    case 'pinned':
      return { icon: Pin, cls: 'update--muted', label: t('badges.update.pinned.label'), title: t('badges.update.pinned.title') }
    case 'semver-pinned':
      return { icon: Tag, cls: 'update--muted', label: t('badges.update.semverPinned.label'), title: t('badges.update.semverPinned.title') }
    case 'monitor':
      return { icon: Eye, cls: 'update--muted', label: t('badges.update.monitor.label'), title: t('badges.update.monitor.title') }
    case 'auth-failed':
    case 'registry-auth':
      return { icon: Lock, cls: 'update--danger', label: t('badges.update.authFailed.label'), title: t('badges.update.authFailed.title') }
    case 'forbidden':
      return { icon: ShieldAlert, cls: 'update--danger', label: t('badges.update.forbidden.label'), title: t('badges.update.forbidden.title') }
    case 'registry-error':
    case 'manifest-mismatch':
      return { icon: AlertCircle, cls: 'update--danger', label: t('badges.update.registryError.label'), title: t('badges.update.registryError.title') }
    default:
      return null
  }
})

const decisionLabels: Record<string, string> = {
  applied: t('badges.decision.applied'),
  allowed: t('badges.decision.allowed'),
  blocked: t('badges.decision.blocked'),
  informational: t('badges.decision.informational'),
  unknown: t('badges.decision.unknown'),
  skipped: t('badges.decision.skipped'),
  unsafe: t('badges.decision.unsafe'),
}

const decisionLabel = computed(() => (props.decision ? (decisionLabels[props.decision] ?? props.decision) : ''))

const title = computed(() => {
  if (!config.value) return undefined
  const base = props.stale ? t('badges.update.staleTooltip', { base: config.value.title }) : config.value.title
  return decisionLabel.value ? `${base} · ${decisionLabel.value}` : base
})
</script>

<template>
  <span
    v-if="config"
    class="update-badge"
    :class="[config.cls, stale && 'update-badge--stale']"
    :title="title"
  >
    <component
      :is="config.icon"
      :size="13"
      :stroke-width="1.75"
      aria-hidden="true"
    />
    <span>{{ config.label }}</span>
  </span>
</template>

<style scoped>
.update-badge {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 21px;
  padding: 0 var(--space-2-5) 0 var(--space-2);
  border-radius: var(--radius-full);
  border: 1px solid transparent;
  font-family: var(--font-cond);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
  white-space: nowrap;
}

.update--ok {
  background: var(--ok-bg);
  border-color: var(--ok-border);
  color: var(--ok);
}

.update--release {
  background: var(--release-bg);
  border-color: var(--release-border);
  color: var(--release);
}

.update--warn {
  background: var(--warn-bg);
  border-color: var(--warn-border);
  color: var(--warn);
}

.update--muted {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--fg-muted);
}

.update--info {
  background: var(--info-bg);
  border-color: var(--info-border);
  color: var(--info);
}

.update--danger {
  background: var(--danger-bg);
  border-color: var(--danger-border);
  color: var(--danger);
}

.update-badge--stale {
  background: transparent;
  border-color: var(--border-default);
  color: var(--fg-faint);
}
</style>
