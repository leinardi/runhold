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
import { Clock } from '@lucide/vue'
import { formatRelative } from '@/composables/useTimeFormat'

const props = defineProps<{
  lastSeenAt: string | null | undefined
  stale?: boolean
}>()

const { t } = useI18n()

const isStale = computed(() => {
  if (props.stale) return true
  if (!props.lastSeenAt) return false
  return Date.now() - new Date(props.lastSeenAt).getTime() > 5 * 60_000
})

const title = computed(() => {
  if (!props.lastSeenAt) return t('badges.stale.noLastSeen')
  return t('badges.stale.lastSeen', { relative: formatRelative(props.lastSeenAt) })
})
</script>

<template>
  <span
    v-if="isStale"
    class="stale-marker"
    :title="title"
    :aria-label="title"
  >
    <Clock
      :size="12"
      :stroke-width="2"
      aria-hidden="true"
    />
    {{ t('badges.stale.label') }}
  </span>
</template>

<style scoped>
.stale-marker {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  font-family: var(--font-cond);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps);
  text-transform: uppercase;
  border-radius: var(--radius-full);
  padding: var(--space-0-5) var(--space-2) var(--space-0-5) var(--space-1-5);
  background: var(--stale-bg, var(--warn-bg));
  border: 1px solid var(--stale-border, var(--warn-border));
  color: var(--stale, var(--warn));
}
</style>
