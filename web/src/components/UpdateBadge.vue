<script setup lang="ts">
import { computed } from 'vue'
import { ArrowDownCircle, ArrowUpCircle, CheckCircle, Eye, Lock, Pin } from '@lucide/vue'

type UpdateStatus =
  | 'current'
  | 'available'
  | 'update-available'
  | 'major'
  | 'pinned'
  | 'monitor'
  | 'auth-failed'
  | 'registry-auth'

const props = defineProps<{
  updateStatus?: string
  stale?: boolean
}>()

// fallow-ignore-next-line complexity
const config = computed(() => {
  switch (props.updateStatus as UpdateStatus | undefined) {
    case 'current':
      return { icon: CheckCircle, cls: 'update--ok', label: 'Current', title: 'Running digest matches the declared reference.' }
    case 'available':
    case 'update-available':
      return { icon: ArrowDownCircle, cls: 'update--warn', label: 'Update available', title: 'Same reference, new digest. DriftLock can apply it.' }
    case 'major':
      return { icon: ArrowUpCircle, cls: 'update--release', label: 'Major available', title: 'Newer major version exists. Informational only; adopt via IaC.' }
    case 'pinned':
      return { icon: Pin, cls: 'update--muted', label: 'Pinned', title: 'Semver-pinned tag; automatic refresh disabled by policy.' }
    case 'monitor':
      return { icon: Eye, cls: 'update--muted', label: 'Monitor only', title: 'Policy: observe but never refresh.' }
    case 'auth-failed':
    case 'registry-auth':
      return { icon: Lock, cls: 'update--danger', label: 'Registry auth failed', title: 'Cannot reach registry; digest check skipped.' }
    default:
      return null
  }
})

const title = computed(() => {
  if (!config.value) return undefined
  return props.stale
    ? `${config.value.title} Agent offline — digest check may be stale.`
    : config.value.title
})
</script>

<template>
  <span
    v-if="config"
    class="update-badge"
    :class="[config.cls, stale && 'update-badge--stale']"
    :title="title"
  >
    <component
      :is="config.icon"
      :size="13"
      :stroke-width="1.75"
      aria-hidden="true"
    />
    <span>{{ config.label }}</span>
  </span>
</template>

<style scoped>
.update-badge {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 21px;
  padding: 0 var(--space-2-5) 0 var(--space-2);
  border-radius: var(--radius-full);
  border: 1px solid transparent;
  font-family: var(--font-cond);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
  white-space: nowrap;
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

.update-badge--stale {
  background: transparent;
  border-color: var(--border-default);
  color: var(--fg-faint);
}
</style>
