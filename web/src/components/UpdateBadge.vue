<script setup lang="ts">
import { computed } from 'vue'
import { CheckCircle, ArrowUpCircle, AlertTriangle, Pin, Eye, ShieldAlert } from '@lucide/vue'

type UpdateStatus = 'current' | 'update-available' | 'major' | 'pinned' | 'monitor' | 'auth-failed'

const props = defineProps<{
  updateStatus?: string
}>()

const config = computed(() => {
  switch (props.updateStatus as UpdateStatus | undefined) {
    case 'current':
      return { icon: CheckCircle, cls: 'update--ok', label: 'Up to date' }
    case 'update-available':
      return { icon: ArrowUpCircle, cls: 'update--release', label: 'Update available' }
    case 'major':
      return { icon: AlertTriangle, cls: 'update--warn', label: 'Major update' }
    case 'pinned':
      return { icon: Pin, cls: 'update--muted', label: 'Pinned' }
    case 'monitor':
      return { icon: Eye, cls: 'update--info', label: 'Monitoring' }
    case 'auth-failed':
      return { icon: ShieldAlert, cls: 'update--danger', label: 'Auth failed' }
    default:
      return null
  }
})
</script>

<template>
  <span
    v-if="config"
    class="update-badge"
    :class="config.cls"
  >
    <component
      :is="config.icon"
      :size="13"
      :stroke-width="2"
      aria-hidden="true"
    />
    <span>{{ config.label }}</span>
  </span>
</template>

<style scoped>
.update-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: var(--text-xs);
  font-weight: 500;
  border-radius: var(--radius-full);
  padding: 2px 8px 2px 6px;
  border: 1px solid transparent;
}

.update--ok {
  background: var(--ok-bg);
  border-color: var(--ok-border);
  color: var(--ok);
}

.update--release {
  background: var(--release-bg);
  border-color: var(--release-border);
  color: var(--release);
}

.update--warn {
  background: var(--warn-bg);
  border-color: var(--warn-border);
  color: var(--warn);
}

.update--muted {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--fg-muted);
}

.update--info {
  background: var(--info-bg);
  border-color: var(--info-border);
  color: var(--info);
}

.update--danger {
  background: var(--danger-bg);
  border-color: var(--danger-border);
  color: var(--danger);
}
</style>
