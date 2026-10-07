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
import { useRouter } from 'vue-router'
import { MapPin } from '@lucide/vue'
import Section from '@/components/detail/Section.vue'
import KV from '@/components/detail/KV.vue'
import NodeChip from '@/components/NodeChip.vue'

defineProps<{
  /** A row with slot "nodes" is filled with the task nodes, each a link to its Node Detail. */
  rows: Array<{ k: string; v?: string | null; mono?: boolean; muted?: boolean; slot?: string }>
  taskNodeIds: string[]
  constraints: string[]
}>()

const { t } = useI18n()
const router = useRouter()
</script>

<template>
  <Section :title="t('workloads.detail.sections.placement')">
    <template #icon>
      <MapPin :size="16" />
    </template>
    <KV :rows="rows">
      <template #nodes>
        <span class="node-chips">
          <NodeChip
            v-for="nodeId in taskNodeIds"
            :key="nodeId"
            :node-id="nodeId"
            clickable
            @click="router.push({ name: 'node-detail', params: { nodeId } })"
          />
        </span>
      </template>
    </KV>
    <!-- Constraints -->
    <div
      v-if="constraints.length"
      style="margin-top: var(--space-3)"
    >
      <div class="section-label">
        {{ t('workloads.detail.fields.placementConstraints') }}
      </div>
      <div
        class="chiplist"
        style="margin-top: var(--space-1-5)"
      >
        <span
          v-for="c in constraints"
          :key="c"
          class="speckip"
        ><span class="ck mono">{{ c }}</span></span>
      </div>
    </div>
  </Section>
</template>

<style scoped src="./detailSection.css"></style>

<style scoped>
.node-chips {
  display: inline-flex;
  flex-wrap: wrap;
  gap: var(--space-1-5);
}
</style>
