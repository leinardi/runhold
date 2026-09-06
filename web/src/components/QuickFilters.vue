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
  QuickFilters — role 2 of the filter bar: a page's ONE exclusive axis.

  Segmented into a single track because that is what says "pick exactly one of these", which loose
  chips could not once facet menus joined the same bar (docs/design_system/components/badges.md).
  A radiogroup rather than a set of toggle buttons, so the axis is one tab stop and the arrow keys
  move between its values the way a radio group is expected to.

  The track scrolls horizontally rather than wrapping internally: the segments must keep reading as
  one axis, so the BAR wraps and the whole group moves down together.
-->

<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'

// Not exported: callers build plain object literals and let inference do the rest, so an exported
// alias would be a public name with no consumer.
type QuickFilterOption = {
  value: string
  label: string
  // Live count for this value, computed by the caller against the other active filters.
  count?: number
}

const props = defineProps<{
  label: string
  options: readonly QuickFilterOption[]
}>()

const model = defineModel<string>({ required: true })

const container = useTemplateRef<HTMLElement>('container')
const buttons = ref<HTMLButtonElement[]>([])

function setButtonRef(el: Element | { $el: Element } | null, index: number) {
  if (el && el instanceof HTMLButtonElement) buttons.value[index] = el
}

const activeIndex = computed(() => props.options.findIndex((o) => o.value === model.value))

// Arrow keys move the selection, as a radiogroup's do — selection follows focus, so an operator
// arrowing across the axis sees each filter applied rather than having to confirm each one.
// Bound to the radios rather than the group: the group itself is never focusable under the roving
// tabindex pattern (W3C APG), so it is not where a key event starts.
function onKeydown(event: KeyboardEvent) {
  const keys = ['ArrowRight', 'ArrowDown', 'ArrowLeft', 'ArrowUp', 'Home', 'End']
  if (!keys.includes(event.key)) return

  event.preventDefault()
  const count = props.options.length
  if (count === 0) return

  const current = activeIndex.value === -1 ? 0 : activeIndex.value
  let next: number
  if (event.key === 'Home') next = 0
  else if (event.key === 'End') next = count - 1
  else if (event.key === 'ArrowRight' || event.key === 'ArrowDown') next = (current + 1) % count
  else next = (current - 1 + count) % count

  const option = props.options[next]
  if (!option) return
  model.value = option.value
  buttons.value[next]?.focus()
}
</script>

<template>
  <span
    ref="container"
    class="fb-seg"
    role="radiogroup"
    :aria-label="label"
  >
    <button
      v-for="(option, index) in options"
      :key="option.value"
      :ref="(el) => setButtonRef(el as Element | null, index)"
      type="button"
      role="radio"
      class="seg"
      :aria-checked="model === option.value"
      :tabindex="model === option.value || (activeIndex === -1 && index === 0) ? 0 : -1"
      @click="model = option.value"
      @keydown="onKeydown"
    >
      {{ option.label }}
      <span
        v-if="option.count !== undefined"
        class="n"
      >{{ option.count }}</span>
    </button>
  </span>
</template>

<style scoped>
.fb-seg {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px;
  flex-wrap: nowrap;
  max-width: 100%;
  overflow-x: auto;
  scrollbar-width: none;
  border: 1px solid var(--border-default);
  background: var(--surface-2);
  border-radius: var(--radius-full);
}

.fb-seg::-webkit-scrollbar {
  display: none;
}

.seg {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 26px;
  padding: 0 var(--space-2-5);
  border: 1px solid transparent;
  border-radius: var(--radius-full);
  background: none;
  white-space: nowrap;
  font-family: inherit;
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  color: var(--fg-muted);
  cursor: pointer;
  transition:
    background var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out);
}

.seg:hover {
  background: var(--surface-3);
  color: var(--fg);
}

.seg[aria-checked='true'] {
  background: var(--primary-bg);
  border-color: var(--primary-border);
  color: var(--primary);
}

.seg:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: -1px;
}

.seg .n {
  font-family: var(--font-mono);
  font-size: var(--text-micro);
  opacity: 0.8;
}

.seg[aria-checked='true'] .n {
  opacity: 1;
}
</style>
