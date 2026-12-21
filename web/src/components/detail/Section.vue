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
withDefaults(defineProps<{
  title: string
  count?: number
  pad?: boolean
}>(), {
  count: undefined,
  pad: true,
})
</script>

<template>
  <div class="card">
    <div class="card-h">
      <span class="ico"><slot name="icon" /></span>
      <span class="t">{{ title }}</span>
      <span
        v-if="count !== undefined"
        class="ct"
      >{{ count }}</span>
      <span class="right"><slot name="right" /></span>
    </div>
    <div
      class="card-b"
      :class="{ 'card-b--nopad': !pad }"
    >
      <slot />
    </div>
  </div>
</template>

<style scoped>
.card { background: var(--surface-2); border: 1px solid var(--border-subtle); border-radius: var(--radius-lg); overflow: hidden; }
.card-h { display: flex; align-items: center; gap: var(--space-2-5); padding: var(--space-3) var(--space-4); border-bottom: 1px solid var(--border-subtle); }
.card-h .t { font-size: var(--text-sm); font-weight: var(--weight-semibold); }
.card-h .ct { color: var(--fg-faint); font-family: var(--font-mono); font-size: var(--text-caption); }
.card-h .ico { color: var(--fg-subtle); display: flex; align-items: center; }
.card-h .right { margin-left: auto; display: flex; align-items: center; gap: var(--space-2); }
.card-b { padding: var(--space-4); }
.card-b--nopad { padding: 0; }

/* An update badge is one line whatever its words: beside a title it leaves no room for, on a phone, it
   goes below it rather than out of the card. The title gives way first. */
@media (max-width: 768px) {
  .card-h:has(.update-badge) { flex-wrap: wrap; }
  .card-h:has(.update-badge) .t { flex: 1 1 min-content; max-width: max-content; }
}
</style>
