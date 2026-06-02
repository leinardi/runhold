<script setup lang="ts">
import { CircleHelp, GitCompare, Undo2, Unplug } from '@lucide/vue'
import { computed } from 'vue'

type DriftType = 'image-drift' | 'rollback' | 'unmanaged' | 'orphaned'

const props = defineProps<{
  type: DriftType
}>()

const label = computed(() => {
  switch (props.type) {
    case 'image-drift': return 'Drift'
    case 'rollback': return 'Rollback'
    case 'unmanaged': return 'Unmanaged'
    default: return 'Orphaned'
  }
})

const icon = computed(() => {
  switch (props.type) {
    case 'image-drift': return GitCompare
    case 'rollback': return Undo2
    case 'unmanaged': return CircleHelp
    default: return Unplug
  }
})
</script>

<template>
  <span
    class="drift-badge"
    :class="`drift-badge--${type}`"
  >
    <component
      :is="icon"
      :size="12"
      :stroke-width="2"
      class="drift-badge__icon"
      aria-hidden="true"
    />
    {{ label }}
  </span>
</template>

<style scoped>
.drift-badge {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 21px;
  padding: 0 9px 0 7px;
  border-radius: var(--radius-full);
  border: 1px solid;
  font-family: var(--font-cond);
  font-weight: 600;
  font-size: 10.5px;
  letter-spacing: 0.04em;
  text-transform: uppercase;
  white-space: nowrap;
}

.drift-badge__icon {
  flex-shrink: 0;
}

.drift-badge--image-drift {
  background: var(--warn-bg);
  border-color: var(--warn-border);
  color: var(--warn-fg);
}

.drift-badge--rollback {
  background: var(--danger-bg);
  border-color: var(--danger-border);
  color: var(--danger-fg);
}

.drift-badge--unmanaged {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--fg-muted);
}

.drift-badge--orphaned {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--fg-muted);
}
</style>
