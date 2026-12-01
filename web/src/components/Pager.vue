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
  Pager — pagination footer component.

  mode="table" (default): range label + prev/next iconact controls.
    Props: from, to, total, hasPrev, hasNext
    Emits: prev, next

  mode="stream": centered "Load older" ghost button for log-style lists.
    Props: loading, hasMore, direction ('older' default; 'newer' when the list reads oldest first,
    so the button and the end marker name the way the log actually extends)
    Emits: loadMore

  Spec: docs/features/ui/visual/layout.md § Pagination.
-->

<script setup lang="ts">
import { nextTick, useTemplateRef, watch } from 'vue'
import { ChevronLeft, ChevronRight, Flag, History } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { focusFirst, isFocusLost, rowFocusTarget } from '@/composables/useFocusReturn'
import { Button } from '@/components/ui/button'
import { formatDateTime } from '@/composables/useTimeFormat'

const props = withDefaults(defineProps<{
  mode?: 'table' | 'stream'
  from?: number
  to?: number
  total?: number
  hasPrev?: boolean
  hasNext?: boolean
  loading?: boolean
  hasMore?: boolean
  direction?: 'older' | 'newer'
  /** Stream mode: when the loaded list's last entry happened, named at the end of the log. */
  edgeAt?: string
}>(), {
  mode: 'table',
  from: 0,
  to: 0,
  total: 0,
  hasPrev: false,
  hasNext: false,
  loading: false,
  hasMore: true,
  direction: 'older',
  edgeAt: undefined,
})

const emit = defineEmits<{
  prev: []
  next: []
  loadMore: []
}>()

const { t } = useI18n()

// Focus goes with the load button, disabled while a page loads and gone after the last (QA-180): it
// comes back to the button while there is more, else to the last row loaded, the one just above.
const root = useTemplateRef<HTMLElement>('root')
let loadPressed = false

function loadMore() {
  loadPressed = true
  emit('loadMore')
}

watch(() => props.loading, async (loading, wasLoading) => {
  if (loading || !wasLoading || !loadPressed) return
  loadPressed = false
  await nextTick()
  if (isFocusLost()) focusFirst(() => root.value?.querySelector('.pg-load'), rowFocusTarget(root.value?.previousElementSibling))
})
</script>

<template>
  <div
    ref="root"
    :class="['pager', { stream: props.mode === 'stream' }]"
    :aria-live="props.mode === 'stream' ? 'polite' : undefined"
  >
    <!-- Table variant -->
    <template v-if="props.mode === 'table'">
      <span class="pg-range">{{ t('pager.range', { from: props.from, to: props.to, total: props.total }) }}</span>
      <div class="pg-ctl">
        <button
          class="iconact"
          :aria-disabled="!props.hasPrev || undefined"
          :aria-label="t('pager.prev')"
          @click="emit('prev')"
        >
          <ChevronLeft
            :size="16"
            aria-hidden="true"
          />
        </button>
        <button
          class="iconact"
          :aria-disabled="!props.hasNext || undefined"
          :aria-label="t('pager.next')"
          @click="emit('next')"
        >
          <ChevronRight
            :size="16"
            aria-hidden="true"
          />
        </button>
      </div>
    </template>

    <!-- Stream variant -->
    <template v-else>
      <div
        class="progress-top"
        :style="{ display: props.loading ? 'block' : 'none' }"
      >
        <i />
      </div>
      <!-- A stream always starts at its first entry, so the range counts what is loaded. -->
      <span
        v-if="props.total"
        class="pg-range"
      >{{ t('pager.range', { from: 1, to: props.to, total: props.total }) }}</span>
      <Button
        v-if="props.hasMore"
        class="pg-load"
        variant="ghost"
        size="sm"
        :disabled="props.loading"
        @click="loadMore"
      >
        <History
          :size="14"
          aria-hidden="true"
        />
        {{ props.direction === 'newer' ? t('pager.loadNewer') : t('pager.loadOlder') }}
      </Button>
      <span
        v-else
        class="pg-end"
      >
        <Flag
          :size="12"
          aria-hidden="true"
        />
        <template v-if="props.edgeAt">
          {{ props.direction === 'newer'
            ? t('pager.endOfLogAt', { time: formatDateTime(props.edgeAt) })
            : t('pager.beginningOfLogAt', { time: formatDateTime(props.edgeAt) }) }}
        </template>
        <template v-else>
          {{ props.direction === 'newer' ? t('pager.endOfLog') : t('pager.beginningOfLog') }}
        </template>
      </span>
    </template>
  </div>
</template>

<style scoped>
/* The button primitive sizes every icon at 16px; the stream pager's history icon is the 14px a
   small button carries in the design system. */
.pager .pg-load :deep(svg) {
  width: var(--space-3-5);
  height: var(--space-3-5);
}
</style>
