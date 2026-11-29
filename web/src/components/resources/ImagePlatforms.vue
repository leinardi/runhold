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
  ImagePlatforms — a multi-arch image's expansion: its index digest, then one row per platform with
  the node that holds it and that platform's own digest.
-->

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Image } from '@/api/images'
import { formatDigest } from '@/lib/digest'
import { useNodeNames } from '@/composables/useNodeNames'

defineProps<{
  indexDigest?: Image['indexDigest']
  nodes: NonNullable<Image['nodes']>
}>()

const { t } = useI18n()
// A node is named as everywhere else in the console, never by a raw ID (QA-182).
const { nameOf } = useNodeNames()
</script>

<template>
  <div class="multiarch-wrap">
    <div
      v-if="indexDigest"
      class="multiarch-index mono faint"
    >
      {{ t('resources.images.indexDigest') }}: {{ formatDigest(indexDigest) }}
    </div>
    <table class="multiarch-tbl">
      <thead>
        <tr>
          <th>{{ t('resources.images.platform') }}</th>
          <th>{{ t('resources.images.node') }}</th>
          <th>{{ t('resources.images.digest') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="nd in nodes"
          :key="`${nd.nodeId}|${nd.platform}|${nd.digest}`"
        >
          <td class="mono">
            {{ nd.platform }}
          </td>
          <td class="faint">
            {{ nameOf(nd.nodeId) ?? nd.nodeId.slice(0, 12) }}
          </td>
          <td class="mono faint">
            {{ formatDigest(nd.digest) }}
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
.multiarch-wrap {
  padding: var(--space-2) var(--space-4);
}

.multiarch-index {
  font-size: var(--text-caption);
  margin-bottom: var(--space-2);
}

.multiarch-tbl {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--text-caption);
}

.multiarch-tbl th,
.multiarch-tbl td {
  padding: 2px var(--space-3);
  text-align: left;
  border-bottom: 1px solid var(--border-subtle);
}

.multiarch-tbl th {
  font-weight: var(--weight-medium);
  color: var(--fg-muted);
}

.faint {
  color: var(--fg-faint);
}
</style>
