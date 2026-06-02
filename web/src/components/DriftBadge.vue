<script setup lang="ts">
import { computed } from 'vue'

type DriftType = 'image-drift' | 'rollback' | 'unmanaged' | 'orphaned'

const props = defineProps<{
  type: DriftType
}>()

const label = computed(() => {
  switch (props.type) {
    case 'image-drift': return 'DRIFT'
    case 'rollback': return 'ROLLBACK'
    case 'unmanaged': return 'UNMANAGED'
    default: return 'ORPHANED'
  }
})
</script>

<template>
  <span
    class="drift-badge"
    :class="`drift-badge--${type}`"
  >{{ label }}</span>
</template>

<style scoped>
.drift-badge {
  display: inline-flex;
  align-items: center;
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.06em;
  border-radius: var(--radius-xs);
  padding: 1px 5px;
  border: 1px solid transparent;
  font-family: var(--font-condensed, var(--font-sans));
}

.drift-badge--image-drift {
  background: var(--badge-drift-bg, var(--warn-bg));
  border-color: var(--badge-drift-border, var(--warn-border));
  color: var(--badge-drift, var(--warn));
}

.drift-badge--rollback {
  background: var(--badge-rollback-bg, var(--info-bg));
  border-color: var(--badge-rollback-border, var(--info-border));
  color: var(--badge-rollback, var(--info));
}

.drift-badge--unmanaged {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--fg-muted);
}

.drift-badge--orphaned {
  background: var(--danger-bg);
  border-color: var(--danger-border);
  color: var(--danger);
}
</style>
