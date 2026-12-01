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

<!--
  SortTh — sortable table header cell.
  Renders a <th> with aria-sort and an inner <button> spanning the full cell.
  The sort glyph stays faint when unsorted, strengthens on hover/focus, and is
  solid --primary when active.
  Cycle: null → asc → desc → null.
  Spec: docs/features/ui/visual/layout.md § Sortable header.
-->

<script setup lang="ts">
import { ArrowUpDown, ArrowUp, ArrowDown } from '@lucide/vue'
import type { SortDir } from '@/lib/sortRows'
import { nextSortDir } from '@/lib/sortRows'

const props = defineProps<{
  sortKey: string
  activeKey: string | null
  dir: SortDir
  numeric?: boolean
}>()

const emit = defineEmits<{
  sort: [key: string, dir: SortDir]
}>()

function isActive(): boolean {
  return props.activeKey === props.sortKey
}

function ariaSortValue(): 'ascending' | 'descending' | 'none' {
  if (!isActive()) return 'none'
  if (props.dir === 'asc') return 'ascending'
  if (props.dir === 'desc') return 'descending'
  return 'none'
}

function handleClick() {
  const current: SortDir = isActive() ? props.dir : null
  const next = nextSortDir(current)
  emit('sort', props.sortKey, next)
}
</script>

<template>
  <th
    class="sortable"
    :class="{ num: props.numeric }"
    :aria-sort="ariaSortValue()"
  >
    <button
      class="th-sort"
      type="button"
      @click="handleClick"
    >
      <slot />
      <ArrowUp
        v-if="isActive() && props.dir === 'asc'"
        :size="12"
        aria-hidden="true"
      />
      <ArrowDown
        v-else-if="isActive() && props.dir === 'desc'"
        :size="12"
        aria-hidden="true"
      />
      <ArrowUpDown
        v-else
        :size="12"
        aria-hidden="true"
      />
    </button>
  </th>
</template>
