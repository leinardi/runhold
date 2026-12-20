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
  FilterBar — the one bar shape every list view uses.

  Holds the caller's controls in the four fixed roles (search, quick filters, facet menus,
  independent toggles — see visual/badges.md § Filter-bar controls) and owns only the tail:
  Clear filters, which appears the moment any control leaves its default, and the "X of Y" tally.
  Both are pinned right and kept together when the bar wraps, so a filtered list always says how
  much it is hiding and always offers the way back.

  The #sort slot leads the tail. A sort is presentation order, not narrowing, so it plays no part in
  `dirty`: Clear filters restores the full set without also throwing away the order the user chose.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { X } from '@lucide/vue'
import { useI18n } from 'vue-i18n'

const props = withDefaults(defineProps<{
  // Accessible name of the group the controls form.
  label: string
  // Rows after filtering, and the total the page could show.
  shown: number
  total: number
  // Whether any control has left its default. Drives Clear filters — a button that does nothing
  // is worse than no button, so it is absent rather than disabled.
  dirty?: boolean
  // What is being counted ("events"), when "40 of 312" alone would not say.
  unit?: string
}>(), { dirty: false, unit: '' })

defineEmits<{ clear: [] }>()

const { t } = useI18n()

// Assembled here rather than interpolated in the template: Vue trims the whitespace around a
// conditional block, which silently ran the unit into the total ("3 of 4events").
const tally = computed(() => {
  const base = `${props.shown} ${t('common.of')} ${props.total}`

  return props.unit ? `${base} ${props.unit}` : base
})
</script>

<template>
  <div
    class="filterbar"
    role="group"
    :aria-label="label"
  >
    <slot />

    <span class="fb-tail">
      <slot name="sort" />

      <button
        v-if="dirty"
        class="fb-clear"
        type="button"
        @click="$emit('clear')"
      >
        <X :size="14" />
        {{ t('common.filters.clear') }}
      </button>

      <!-- Polite, not assertive: the tally changing is the expected result of the operator's own
           keystroke, so it should reach a screen reader without interrupting them. -->
      <span
        class="fb-count"
        aria-live="polite"
      >{{ tally }}</span>
    </span>
  </div>
</template>

<style scoped>
.filterbar {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-bottom: var(--space-3-5);
  flex-wrap: wrap;
}

/* Separator between control roles, styled here so every bar's separator looks the same
   (console.css .filterbar .fb-sep). Deep, because a bar's controls are slot content owned by
   the page that passes them in. */
:deep(.fb-sep) {
  width: 1px;
  height: 20px;
  background: var(--border-subtle);
  margin: 0 var(--space-0-5);
  flex: none;
}

/* Tail — kept together and pushed right, so a wrapping bar never strands the tally
   on its own line away from Clear filters. */
.fb-tail {
  flex-wrap: wrap;
  justify-content: flex-end;
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-left: auto;
}

.fb-clear {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 30px;
  padding: 0 var(--space-2-5);
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  background: none;
  color: var(--fg-muted);
  font-family: inherit;
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  cursor: pointer;
  white-space: nowrap;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out);
}

.fb-clear:hover {
  background: var(--surface-2);
  color: var(--fg);
}

.fb-clear:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}

.fb-count {
  font-size: var(--text-caption);
  color: var(--fg-faint);
  white-space: nowrap;
}
</style>
