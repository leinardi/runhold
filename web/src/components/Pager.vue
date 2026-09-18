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

  Spec: docs/design_system/preview/pagination.html.
-->

<script setup lang="ts">
import { ChevronLeft, ChevronRight } from '@lucide/vue'
import { useI18n } from 'vue-i18n'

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
})

const emit = defineEmits<{
  prev: []
  next: []
  loadMore: []
}>()

const { t } = useI18n()
</script>

<template>
  <div :class="['pager', { stream: props.mode === 'stream' }]">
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
      <button
        v-if="props.hasMore"
        class="dl-btn dl-btn-ghost"
        :disabled="props.loading"
        @click="emit('loadMore')"
      >
        {{ props.direction === 'newer' ? t('pager.loadNewer') : t('pager.loadOlder') }}
      </button>
      <span
        v-else
        class="pg-end"
      >
        {{ props.direction === 'newer' ? t('pager.endOfLog') : t('pager.beginningOfLog') }}
      </span>
    </template>
  </div>
</template>
