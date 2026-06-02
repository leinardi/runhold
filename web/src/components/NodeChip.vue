<script setup lang="ts">
defineProps<{
  nodeId: string
}>()
</script>

<template>
  <span class="node-chip">{{ nodeId }}</span>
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
