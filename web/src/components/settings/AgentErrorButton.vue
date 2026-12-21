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
  The Last error cell's disclosure: one truncated line of the verbatim message, which opens the full
  message into its own row (the row belongs to the table, so the section renders it). Not a tooltip:
  a .has-tip is nowrap and would run a daemon-socket error off the viewport, and it cannot be copied.
-->

<script setup lang="ts">
import { ChevronDown, ChevronUp, CircleAlert } from '@lucide/vue'
import { useI18n } from 'vue-i18n'

defineProps<{
  hostname: string
  error: string
  open: boolean
}>()

defineEmits<{ toggle: [] }>()

const { t } = useI18n()
</script>

<template>
  <button
    type="button"
    class="agent-err"
    :aria-expanded="open"
    :aria-label="open
      ? t('settings.agents.hideError', { hostname })
      : t('settings.agents.showError', { hostname })"
    @click="$emit('toggle')"
  >
    <CircleAlert
      :size="13"
      aria-hidden="true"
    />
    <span class="agent-err-t">{{ error }}</span>
    <component
      :is="open ? ChevronUp : ChevronDown"
      :size="13"
      aria-hidden="true"
    />
  </button>
</template>

<style scoped>
/* min-width 0: in a phone's card the cell is a flex row, and the button must shrink there for its
   text's ellipsis to keep the chevron in view. */
.agent-err {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  min-width: 0;
  max-width: 100%;
  padding: 0;
  border: none;
  background: none;
  text-align: left;
  color: var(--warn-fg);
  font-family: var(--font-sans);
  font-size: var(--text-caption);
  cursor: pointer;
}

.agent-err > svg {
  flex: none;
}

/* A real cap: under table-layout auto a td max-width is advisory, so the column is sized from this
   element's intrinsic nowrap width unless it is bounded here. The cell's own cap
   (settingsSection.css .agent-err-cell) binds first, as the prototype's does. */
.agent-err .agent-err-t {
  flex: 0 1 auto;
  max-width: 220px;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.agent-err:hover .agent-err-t,
.agent-err:focus-visible .agent-err-t {
  text-decoration: underline;
}
</style>
