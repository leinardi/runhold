<script setup lang="ts">
import { computed } from 'vue'

type WorkloadType = 'swarm' | 'compose' | 'standalone'

const props = defineProps<{
  workloadType: WorkloadType
  size?: 'sm' | 'lg'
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
    :class="[`type-chip--${workloadType}`, size === 'lg' && 'type-chip--lg']"
  >{{ label }}</span>
</template>

<style scoped>
.type-chip {
  display: inline-flex;
  align-items: center;
  font-size: var(--text-caption);
  font-weight: 500;
  border-radius: var(--radius-sm);
  padding: 1px 6px;
  border: 1px solid var(--border-default);
  background: var(--surface-3);
  color: var(--fg-muted);
}

.type-chip--lg {
  font-size: 13px;
  padding: 2px 10px;
}
</style>
