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
  height: 20px;
  padding: 0 var(--space-2-5);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  border-radius: var(--radius-xs);
  border: 1px solid var(--border-default);
  background: var(--surface-3);
  color: var(--fg-muted);
}

.type-chip--lg {
  height: 30px;
  padding: 0 var(--space-3);
  border-radius: var(--radius-full);
  font-size: var(--text-sm);
}
</style>
