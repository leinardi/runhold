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

type ConditionType =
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
  type: ConditionType | string
}>()

const { t } = useI18n()

// fallow-ignore-next-line complexity
const config = computed(() => {
  switch (props.type) {
    case 'image-digest-drift':
    case 'image-drift':
      return {
        cls: 'drift',
        icon: GitCompare,
        label: t('badges.condition.imageDrift.label'),
        title: t('badges.condition.imageDrift.title'),
      }
    case 'rollback-detected':
    case 'rollback':
      return {
        cls: 'rollback',
        icon: Undo2,
        label: t('badges.condition.rollback.label'),
        title: t('badges.condition.rollback.title'),
      }
    case 'unmanaged-resource':
    case 'unmanaged':
      return {
        cls: 'unmanaged',
        icon: CircleHelp,
        label: t('badges.condition.unmanaged.label'),
        title: t('badges.condition.unmanaged.title'),
      }
    case 'agent-offline':
      return {
        cls: 'agent',
        icon: WifiOff,
        label: t('badges.condition.agentOffline.label'),
        title: t('badges.condition.agentOffline.title'),
      }
    case 'orphaned-compose-container':
    case 'orphaned':
      return {
        cls: 'orphaned',
        icon: Unplug,
        label: t('badges.condition.orphaned.label'),
        title: t('badges.condition.orphaned.title'),
      }
    default:
      return {
        cls: 'unmanaged',
        icon: TriangleAlert,
        label: null,
        title: null,
      }
  }
})
</script>

<template>
  <span
    class="badge"
    :class="config.cls"
    :title="config.title ?? props.type"
  >
    <component
      :is="config.icon"
      :size="12"
      :stroke-width="1.75"
      aria-hidden="true"
    />
    {{ config.label ?? props.type }}
  </span>
</template>
