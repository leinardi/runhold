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
defineProps<{
  active?: boolean
  count?: number
}>()

defineEmits<{
  click: [event: MouseEvent]
}>()
</script>

<template>
  <button
    class="filter-chip"
    :class="{ 'filter-chip--active': active }"
    :aria-pressed="active"
    @click="$emit('click', $event)"
  >
    <slot />
    <span
      v-if="count !== undefined"
      class="filter-chip__count"
    >{{ count }}</span>
  </button>
</template>

<style scoped>
.filter-chip {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 30px;
  padding: 0 var(--space-3);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  border-radius: var(--radius-full);
  border: 1px solid var(--border-default);
  background: var(--surface-2);
  color: var(--fg-muted);
  cursor: pointer;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out),
    border-color var(--dur-fast) var(--ease-out);
}

.filter-chip:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.filter-chip--active {
  background: var(--primary-bg);
  border-color: var(--primary-border);
  color: var(--primary);
}

.filter-chip:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}

.filter-chip__count {
  font-family: var(--font-mono);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  opacity: 0.8;
}
</style>
