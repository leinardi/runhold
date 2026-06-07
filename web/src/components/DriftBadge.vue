<script setup lang="ts">
import { CircleHelp, GitCompare, TriangleAlert, Undo2, Unplug, WifiOff } from '@lucide/vue'
import { computed } from 'vue'

type DriftType =
  | 'image-digest-drift'
  | 'rollback-detected'
  | 'unmanaged-resource'
  | 'orphaned-compose-container'
  | 'agent-offline'
  | 'image-drift'
  | 'rollback'
  | 'unmanaged'
  | 'orphaned'

const props = defineProps<{
  type: DriftType | string
}>()

// fallow-ignore-next-line complexity
const config = computed(() => {
  switch (props.type) {
    case 'image-digest-drift':
    case 'image-drift':
      return {
        cls: 'drift-badge--drift',
        icon: GitCompare,
        label: 'Digest drift',
        title: 'Running digest differs from the declared reference.',
      }
    case 'rollback-detected':
    case 'rollback':
      return {
        cls: 'drift-badge--rollback',
        icon: Undo2,
        label: 'Rollback detected',
        title: 'An update was rolled back to the previous spec.',
      }
    case 'unmanaged-resource':
    case 'unmanaged':
      return {
        cls: 'drift-badge--unmanaged',
        icon: CircleHelp,
        label: 'Unmanaged',
        title: 'Not declared in IaC. DriftLock observes but does not manage it.',
      }
    case 'agent-offline':
      return {
        cls: 'drift-badge--agent',
        icon: WifiOff,
        label: 'Agent offline',
        title: "The node's agent is unreachable; state may be stale.",
      }
    case 'orphaned-compose-container':
    case 'orphaned':
      return {
        cls: 'drift-badge--orphaned',
        icon: Unplug,
        label: 'Orphaned container',
        title: 'A Compose container whose project is no longer declared.',
      }
    default:
      return {
        cls: 'drift-badge--unmanaged',
        icon: TriangleAlert,
        label: props.type,
        title: props.type,
      }
  }
})
</script>

<template>
  <span
    class="drift-badge"
    :class="config.cls"
    :title="config.title"
  >
    <component
      :is="config.icon"
      :size="12"
      :stroke-width="1.75"
      class="drift-badge__icon"
      aria-hidden="true"
    />
    {{ config.label }}
  </span>
</template>

<style scoped>
.drift-badge {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 21px;
  padding: 0 var(--space-2-5) 0 var(--space-2);
  border-radius: var(--radius-full);
  border: 1px solid;
  font-family: var(--font-cond);
  font-weight: var(--weight-semibold);
  font-size: var(--text-caption);
  letter-spacing: var(--tracking-caps);
  text-transform: uppercase;
  white-space: nowrap;
}

.drift-badge__icon {
  flex-shrink: 0;
}

.drift-badge--drift {
  background: var(--warn-bg);
  border-color: var(--warn-border);
  color: var(--badge-drift);
}

.drift-badge--rollback {
  background: var(--danger-bg);
  border-color: var(--danger-border);
  color: var(--badge-rollback);
}

.drift-badge--unmanaged {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--badge-unmanaged);
}

.drift-badge--orphaned {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--badge-orphaned);
}

.drift-badge--agent {
  background: var(--warn-bg);
  border-color: var(--warn-border);
  color: var(--badge-agent);
}
</style>
