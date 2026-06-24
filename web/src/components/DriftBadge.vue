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
import { CircleHelp, GitCompare, TriangleAlert, Undo2, Unplug, WifiOff } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

type DriftType =
  | 'image-digest-drift'
  | 'rollback-detected'
  | 'unmanaged-resource'
  | 'orphaned-compose-container'
  | 'agent-offline'
  | 'image-drift'
  | 'rollback'
  | 'unmanaged'
  | 'orphaned'

const props = defineProps<{
  type: DriftType | string
}>()

const { t } = useI18n()

// fallow-ignore-next-line complexity
const config = computed(() => {
  switch (props.type) {
    case 'image-digest-drift':
    case 'image-drift':
      return {
        cls: 'drift-badge--drift',
        icon: GitCompare,
        label: t('badges.drift.imageDrift.label'),
        title: t('badges.drift.imageDrift.title'),
      }
    case 'rollback-detected':
    case 'rollback':
      return {
        cls: 'drift-badge--rollback',
        icon: Undo2,
        label: t('badges.drift.rollback.label'),
        title: t('badges.drift.rollback.title'),
      }
    case 'unmanaged-resource':
    case 'unmanaged':
      return {
        cls: 'drift-badge--unmanaged',
        icon: CircleHelp,
        label: t('badges.drift.unmanaged.label'),
        title: t('badges.drift.unmanaged.title'),
      }
    case 'agent-offline':
      return {
        cls: 'drift-badge--agent',
        icon: WifiOff,
        label: t('badges.drift.agentOffline.label'),
        title: t('badges.drift.agentOffline.title'),
      }
    case 'orphaned-compose-container':
    case 'orphaned':
      return {
        cls: 'drift-badge--orphaned',
        icon: Unplug,
        label: t('badges.drift.orphaned.label'),
        title: t('badges.drift.orphaned.title'),
      }
    default:
      return {
        cls: 'drift-badge--unmanaged',
        icon: TriangleAlert,
        label: null,
        title: null,
      }
  }
})
</script>

<template>
  <span
    class="drift-badge"
    :class="config.cls"
    :title="config.title ?? props.type"
  >
    <component
      :is="config.icon"
      :size="12"
      :stroke-width="1.75"
      class="drift-badge__icon"
      aria-hidden="true"
    />
    {{ config.label ?? props.type }}
  </span>
</template>

<style scoped>
.drift-badge {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 21px;
  padding: 0 var(--space-2-5) 0 var(--space-2);
  border-radius: var(--radius-full);
  border: 1px solid;
  font-family: var(--font-cond);
  font-weight: var(--weight-semibold);
  font-size: var(--text-caption);
  letter-spacing: var(--tracking-caps);
  text-transform: uppercase;
  white-space: nowrap;
}

.drift-badge__icon {
  flex-shrink: 0;
}

.drift-badge--drift {
  background: var(--warn-bg);
  border-color: var(--warn-border);
  color: var(--badge-drift);
}

.drift-badge--rollback {
  background: var(--danger-bg);
  border-color: var(--danger-border);
  color: var(--badge-rollback);
}

.drift-badge--unmanaged {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--badge-unmanaged);
}

.drift-badge--orphaned {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--badge-orphaned);
}

.drift-badge--agent {
  background: var(--warn-bg);
  border-color: var(--warn-border);
  color: var(--badge-agent);
}
</style>
