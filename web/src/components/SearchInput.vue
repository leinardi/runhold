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
import { Search, X } from '@lucide/vue'

withDefaults(defineProps<{
  modelValue: string
  /**
   * What this box filters, in the caller's words. It is the aria-label too, as it is in the
   * prototype: a search box announced as "Search" says less than the placeholder already shows.
   * Required, so no surface can fall back to an untranslated default.
   */
  placeholder: string
  /**
   * How much room the box asks for. A name rather than a pixel count: the widths are the
   * prototype's, they belong to the component that draws the box, and a caller that wants a new
   * one is describing a new size rather than nudging its own.
   */
  size?: 'compact' | 'default' | 'wide'
  variant?: 'default' | 'filter'
}>(), {
  size: 'default',
  variant: 'default',
})

const emit = defineEmits<{
  'update:modelValue': [value: string]
}>()

const { t } = useI18n()
</script>

<template>
  <div
    class="search-input"
    :class="[`search-input--${size}`, { 'search-input--filter': variant === 'filter' }]"
  >
    <Search
      class="search-input__icon"
      :size="14"
      :stroke-width="1.75"
      aria-hidden="true"
    />
    <input
      class="search-input__field"
      :value="modelValue"
      :placeholder="placeholder"
      :aria-label="placeholder"
      type="search"
      @input="emit('update:modelValue', ($event.target as HTMLInputElement).value)"
    >
    <button
      v-if="modelValue"
      class="search-input__clear"
      :aria-label="t('common.action.clearSearch')"
      @click="emit('update:modelValue', '')"
    >
      <X
        :size="13"
        :stroke-width="1.75"
      />
    </button>
  </div>
</template>

<style scoped>
/* The three widths, declared once here so no call site carries a pixel count. `default` and `wide`
   are the prototype's own (common.jsx SearchInput, 240; MiscViews.jsx Activity, 260). `compact`
   is not: the prototype's drawer toolbar box (console.css .logs-search) is unconstrained —
   `flex: 1; min-width: 150px`, no maximum — and 180px is what LogsTab.vue has asked for since it
   was written. Kept as it is rather than widened here, because changing how the logs toolbar lays
   out is a change to that toolbar, not to this box's prop shape. */
.search-input {
  --search-input-width: 240px;
  display: flex;
  align-items: center;
  gap: var(--space-2);
  height: 28px;
  padding: 0 var(--space-2-5);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-2);
  min-width: 150px;
  flex: 1 1 var(--search-input-width);
  max-width: var(--search-input-width);
}

.search-input--compact {
  --search-input-width: 180px;
}

.search-input--wide {
  --search-input-width: 260px;
}

.search-input:focus-within {
  border-color: var(--ring);
}

.search-input__icon {
  color: var(--fg-faint);
  flex-shrink: 0;
}

.search-input__field {
  background: none;
  border: none;
  outline: none;
  color: var(--fg);
  font-family: var(--font-mono);
  font-size: var(--text-sm);
  flex: 1;
  min-width: 0;
  padding-inline: 2px;
}

.search-input--filter {
  height: 30px;
}

.search-input--filter .search-input__field {
  font-family: var(--font-sans);
}

.search-input--filter:focus-within {
  border-color: var(--primary);
  box-shadow: 0 0 0 3px var(--ring);
}

.search-input__field::placeholder {
  font-family: var(--font-sans);
  color: var(--fg-faint);
}

.search-input__clear {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: none;
  border: none;
  padding: 0;
  cursor: pointer;
  color: var(--fg-faint);
  flex-shrink: 0;
}

.search-input__clear:hover {
  color: var(--fg);
}
</style>
