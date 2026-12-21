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

type WorkloadType = 'swarm' | 'compose' | 'standalone'

const props = defineProps<{
  workloadType: WorkloadType
  size?: 'sm' | 'lg'
}>()

const { t } = useI18n()

const label = computed(() => {
  switch (props.workloadType) {
    case 'swarm': return t('badges.workloadType.swarm')
    case 'compose': return t('badges.workloadType.compose')
    default: return t('badges.workloadType.standalone')
  }
})
</script>

<template>
  <span
    class="type-chip"
    :class="[`type-chip--${workloadType}`, size === 'lg' && 'type-chip--lg']"
  >{{ label }}</span>
</template>

<style scoped>
.type-chip {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 var(--space-2);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  border-radius: var(--radius-xs);
  border: 1px solid var(--border-subtle);
  background: var(--surface-3);
  color: var(--fg-muted);
}

.type-chip--lg {
  height: 24px;
  font-size: var(--text-caption);
}
</style>
