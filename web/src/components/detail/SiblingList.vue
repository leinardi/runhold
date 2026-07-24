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
import { useI18n } from 'vue-i18n'

interface Sibling {
  id: string
  label: string
  isCurrent: boolean
  hasContainer: boolean
}

defineProps<{ siblings: Sibling[] }>()

const emit = defineEmits<{
  'open-container': [id: string]
  'open-task': [id: string]
}>()

const { t } = useI18n()
</script>

<template>
  <div class="sib-list">
    <button
      v-for="s in siblings"
      :key="s.id"
      class="sib"
      :class="{ current: s.isCurrent }"
      :disabled="s.isCurrent"
      @click="s.hasContainer ? emit('open-container', s.id) : emit('open-task', s.id)"
    >
      <span class="sib-id mono">{{ s.label }}</span>
      <span
        v-if="s.isCurrent"
        class="sib-tag"
      >{{ t('detail.siblings.current') }}</span>
      <span
        v-else-if="!s.hasContainer"
        class="sib-go mono"
      >{{ t('detail.siblings.taskOnly') }}</span>
    </button>
    <p
      v-if="!siblings.length"
      class="spec-empty"
    >
      {{ t('detail.siblings.empty') }}
    </p>
  </div>
</template>

<style scoped>
.mono { font-family: var(--font-mono); font-size: var(--text-caption); }
</style>
