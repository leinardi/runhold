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
  ImagesTableHead — the Images table's header row: every column sorts but the two digests, whose
  order means nothing, and Actions.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import SortTh from '@/components/SortTh.vue'
import type { SortDir } from '@/lib/sortRows'
import { IMAGE_COLUMNS, isImageSortKey, type ImageColumn } from '@/pages/resources/kinds'

defineProps<{
  sortKey: string | null
  sortDir: SortDir
}>()

const emit = defineEmits<{
  sort: [key: string, dir: SortDir]
}>()

const { t } = useI18n()

// One label per column, spelled out so the i18n linter sees every key.
const labels = computed<Record<ImageColumn, string>>(() => ({
  imageRef: t('resources.images.col.imageRef'),
  registry: t('resources.images.col.registry'),
  updateState: t('resources.images.col.updateState'),
  releaseStatus: t('resources.images.col.release'),
  sizeBytes: t('resources.images.col.size'),
  failureClass: t('resources.images.col.failureClass'),
  policySource: t('resources.images.col.policySource'),
  runningDigest: t('resources.images.col.runningDigest'),
  remoteDigest: t('resources.images.col.remoteDigest'),
  lastCheckAt: t('resources.images.col.lastCheckAt'),
  usedBy: t('resources.images.col.usedBy'),
}))

// Right-aligned, header included, over the right-aligned figures below them.
const NUMERIC_COLUMNS = new Set<ImageColumn>(['sizeBytes', 'usedBy'])
</script>

<template>
  <thead>
    <tr>
      <template
        v-for="col in IMAGE_COLUMNS"
        :key="col"
      >
        <SortTh
          v-if="isImageSortKey(col)"
          :sort-key="col"
          :active-key="sortKey"
          :dir="sortDir"
          :numeric="NUMERIC_COLUMNS.has(col)"
          @sort="(sorted, dir) => emit('sort', sorted, dir)"
        >
          {{ labels[col] }}
        </SortTh>
        <th v-else>
          {{ labels[col] }}
        </th>
      </template>
      <th class="col-actions">
        {{ t('resources.images.col.actions') }}
      </th>
    </tr>
  </thead>
</template>
