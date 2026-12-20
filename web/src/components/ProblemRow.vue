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
import { ChevronRight } from '@lucide/vue'
import type { DisplayProblem } from '@/composables/useProblems'
import { formatDateTimeWithZone, useRelativeTime } from '@/composables/useTimeFormat'
import { joinSentences } from '@/lib/punctuation'

const props = defineProps<{ problem: DisplayProblem }>()

const { t } = useI18n()
const relative = useRelativeTime(() => props.problem.since)
const since = computed(() => {
  if (!props.problem.since || !relative.value) return null
  const time = relative.value
  return {
    label: props.problem.lastContact ? t('dashboard.page.problemLastContact', { time }) : t('dashboard.page.problemSince', { time }),
    absolute: formatDateTimeWithZone(props.problem.since),
  }
})
</script>

<template>
  <!-- A row with nowhere to go is text, not a button: a control that does nothing when pressed
       would be a lie to the keyboard and to assistive technology alike. -->
  <component
    :is="problem.navigate ? 'button' : 'div'"
    class="prob-row"
    :class="{ 'prob-row--static': !problem.navigate }"
    @click="problem.navigate?.()"
  >
    <span
      class="prob-ic"
      :class="problem.severity"
      aria-hidden="true"
    >
      <component
        :is="problem.icon"
        :size="16"
        :stroke-width="1.75"
      />
    </span>
    <span class="prob-main">
      <span class="prob-main__nm">{{ problem.title }}</span>
      <!-- The API keeps timestamps out of detail, so the reader's locale formats when it started. It
           joins the detail's own text rather than a <time> of its own, so the row reads as one
           sentence; the absolute form is on hover. -->
      <span
        class="prob-main__dt"
        :title="since?.absolute"
      >{{ joinSentences([problem.detail, since?.label]) }}</span>
    </span>
    <span
      class="prob-tag"
      :class="problem.severity"
    >{{ problem.kind }}</span>
    <ChevronRight
      v-if="problem.navigate"
      :size="16"
      :stroke-width="1.75"
      class="prob-row__chevron"
      aria-hidden="true"
    />
  </component>
</template>

<style scoped>
.prob-row {
  width: 100%;
  display: flex;
  align-items: center;
  gap: var(--space-3-5);
  /* Density-aware, as every list row is (theming-and-i18n.md): 14px comfortable, 10px compact. */
  padding: calc(var(--density-cell-padding-y) + var(--space-0-5)) var(--space-4);
  background: none;
  border: none;
  border-bottom: 1px solid var(--border-subtle);
  text-align: left;
  cursor: pointer;
  transition: background var(--dur-fast) var(--ease-out);
}

.prob-row:last-child {
  border-bottom: none;
}

.prob-row:hover {
  background: var(--surface-1);
}

.prob-row--static {
  cursor: default;
}

.prob-row--static:hover {
  background: none;
}

.prob-row:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: -2px;
}

.prob-ic {
  width: 32px;
  height: 32px;
  flex: none;
  border-radius: var(--radius-md);
  display: flex;
  align-items: center;
  justify-content: center;
}

.prob-ic.danger {
  background: var(--danger-bg);
  color: var(--danger-fg);
  border: 1px solid var(--danger-border);
}

.prob-ic.warn {
  background: var(--warn-bg);
  color: var(--warn-fg);
  border: 1px solid var(--warn-border);
}

.prob-main {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: var(--space-0-5);
  min-width: 0;
}

/* Wraps at every width: an ellipsised title on a phone hid which object the problem is about. */
.prob-main__nm {
  font-size: var(--text-base);
  font-weight: var(--weight-semibold);
  color: var(--fg);
  overflow-wrap: anywhere;
}

/* Wraps rather than truncating: the actionable end of an error is usually its last words. It
   breaks anywhere too, since a registry URL has no space to wrap at and ran under the tag. */
.prob-main__dt {
  font-size: var(--text-caption);
  color: var(--fg-subtle);
  overflow-wrap: anywhere;
}

.prob-tag {
  font-family: var(--font-cond);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  text-transform: uppercase;
  letter-spacing: var(--tracking-caps-tight);
  padding: var(--space-0-5) var(--space-2);
  border-radius: var(--radius-full);
  border: 1px solid;
  white-space: nowrap;
  flex-shrink: 0;
}

.prob-tag.danger {
  color: var(--danger-fg);
  background: var(--danger-bg);
  border-color: var(--danger-border);
}

.prob-tag.warn {
  color: var(--warn-fg);
  background: var(--warn-bg);
  border-color: var(--warn-border);
}

.prob-row__chevron {
  color: var(--fg-faint);
  flex-shrink: 0;
}
</style>
