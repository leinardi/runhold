<script setup lang="ts">
import { computed } from 'vue'

type WorkloadType = 'swarm' | 'compose' | 'standalone'

const props = defineProps<{
  workloadType: WorkloadType
}>()

const label = computed(() => {
  switch (props.workloadType) {
    case 'swarm': return 'Swarm'
    case 'compose': return 'Compose'
    default: return 'Standalone'
  }
})
</script>

<template>
  <span
    class="type-chip"
    :class="`type-chip--${workloadType}`"
  >{{ label }}</span>
</template>

<style scoped>
.type-chip {
  display: inline-flex;
  align-items: center;
  font-size: var(--text-xs);
  font-weight: 500;
  border-radius: var(--radius-xs);
  padding: 1px 6px;
  border: 1px solid var(--border-default);
  background: var(--surface-3);
  color: var(--fg-muted);
}
</style>
