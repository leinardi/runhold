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
  - The heading every list and settings page opens with: a title, a line saying what the page is
  - for, and optionally the actions that belong to the page rather than to a row.
  -
  - Eight pages carried their own copy of this markup and its CSS, and the copies had drifted: four
  - laid it out as a block, two as a space-between flex row aligned to the top. The rule here is
  - ported from ui_kits/console/console.css at 90085d42 (`.page-head`) — a flex row aligned to the
  - baseline of the text, with the actions pushed to the end by `margin-left: auto`.
  -->

<script setup lang="ts">
defineProps<{
  heading: string
  /** One line on what the page is for. Pass the `sub` slot instead when it is not just a string. */
  sub?: string
}>()
</script>

<template>
  <div class="page-head">
    <div>
      <h1>{{ heading }}</h1>
      <p class="sub">
        <slot name="sub">
          {{ sub }}
        </slot>
      </p>
    </div>
    <div
      v-if="$slots.actions"
      class="actions"
    >
      <slot name="actions" />
    </div>
  </div>
</template>

<style scoped>
.page-head {
  display: flex;
  align-items: flex-end;
  gap: var(--space-4);
  margin-bottom: var(--space-5);
  line-height: normal;
}

.page-head h1 {
  font-size: var(--text-3xl);
  font-weight: var(--weight-semibold);
  color: var(--fg);
  margin: 0;
  letter-spacing: -0.01em;
}

.sub {
  font-size: var(--text-sm);
  color: var(--fg-subtle);
  margin: 0;
}

.actions {
  margin-left: auto;
  display: flex;
  gap: var(--space-2-5);
}
</style>
