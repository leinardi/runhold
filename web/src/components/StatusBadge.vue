<script setup lang="ts">
import { computed } from 'vue'
import { CheckCircle, AlertCircle, Clock, Pause, XCircle } from '@lucide/vue'

type Status = 'running' | 'restarting' | 'pending' | 'paused' | 'failed' | 'complete' | 'shutdown' | 'starting'

const props = defineProps<{
  status: Status
}>()

const config = computed(() => {
  switch (props.status) {
    case 'running':
    case 'complete':
      return { icon: CheckCircle, cls: 'status--ok', label: props.status }
    case 'restarting':
    case 'starting':
      return { icon: Clock, cls: 'status--warn', label: props.status }
    case 'pending':
      return { icon: Clock, cls: 'status--info', label: props.status }
    case 'paused':
      return { icon: Pause, cls: 'status--muted', label: props.status }
    case 'failed':
    case 'shutdown':
      return { icon: XCircle, cls: 'status--danger', label: props.status }
    default:
      return { icon: AlertCircle, cls: 'status--muted', label: props.status }
  }
})
</script>

<template>
  <span
    class="status-badge"
    :class="config.cls"
  >
    <component
      :is="config.icon"
      :size="13"
      :stroke-width="2"
      class="status-badge__icon"
      aria-hidden="true"
    />
    <span class="status-badge__label">{{ config.label }}</span>
  </span>
</template>

<style scoped>
.status-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: var(--text-xs);
  font-weight: 500;
  border-radius: var(--radius-full);
  padding: 2px 8px 2px 6px;
  border: 1px solid transparent;
  text-transform: capitalize;
}

.status--ok {
  background: var(--ok-bg);
  border-color: var(--ok-border);
  color: var(--ok);
}

.status--warn {
  background: var(--warn-bg);
  border-color: var(--warn-border);
  color: var(--warn);
}

.status--danger {
  background: var(--danger-bg);
  border-color: var(--danger-border);
  color: var(--danger);
}

.status--info {
  background: var(--info-bg);
  border-color: var(--info-border);
  color: var(--info);
}

.status--muted {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--fg-muted);
}

.status-badge__icon {
  flex-shrink: 0;
}
</style>
