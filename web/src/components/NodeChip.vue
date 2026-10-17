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
import { useNodeHostname } from '@/composables/useNodeHostname'

const props = defineProps<{
  nodeId?: string | null
  fallback?: string
  /** A button to the node, as a detail header's chip is; a plain label everywhere else. */
  clickable?: boolean
}>()

const emit = defineEmits<{ click: [event: MouseEvent] }>()

const { hostname } = useNodeHostname(
  () => props.nodeId,
  () => props.fallback,
)
</script>

<template>
  <button
    v-if="hostname && clickable"
    class="node-chip node-chip--clickable"
    @click="emit('click', $event)"
  >
    {{ hostname }}
  </button>
  <span
    v-else-if="hostname"
    class="node-chip"
  >{{ hostname }}</span>
</template>

<style scoped>
.node-chip {
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--fg-subtle);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-xs);
  padding: 1px 6px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 160px;
  display: inline-block;
  vertical-align: middle;
}
.node-chip--clickable {
  background: var(--surface-1);
  cursor: pointer;
}

.node-chip--clickable:hover {
  color: var(--fg);
  border-color: var(--border-default);
  background: var(--surface-3);
}
</style>
