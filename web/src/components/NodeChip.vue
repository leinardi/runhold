<script setup lang="ts">
import { useNodeHostname } from '@/composables/useNodeHostname'

const props = defineProps<{
  nodeId?: string | null
  fallback?: string
}>()

const { hostname } = useNodeHostname(
  () => props.nodeId,
  () => props.fallback,
)
</script>

<template>
  <span
    v-if="hostname"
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
</style>
