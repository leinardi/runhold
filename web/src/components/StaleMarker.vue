<script setup lang="ts">
import { computed } from 'vue'
import { Clock } from '@lucide/vue'

const props = defineProps<{
  lastSeenAt: string | null | undefined
  stale?: boolean
}>()

function formatRelative(dateStr: string): string {
  const diff = Date.now() - new Date(dateStr).getTime()
  const mins = Math.floor(diff / 60_000)
  const hours = Math.floor(diff / 3_600_000)
  const days = Math.floor(diff / 86_400_000)
  if (mins < 60) return `${mins}m ago`
  if (hours < 24) return `${hours}h ago`
  return `${days}d ago`
}

const isStale = computed(() => {
  if (props.stale) return true
  if (!props.lastSeenAt) return false
  return Date.now() - new Date(props.lastSeenAt).getTime() > 5 * 60_000
})

const title = computed(() => {
  if (!props.lastSeenAt) return 'Data may be stale.'
  return `Last seen ${formatRelative(props.lastSeenAt)}`
})
</script>

<template>
  <span
    v-if="isStale"
    class="stale-marker"
    :title="title"
    :aria-label="title"
  >
    <Clock
      :size="12"
      :stroke-width="2"
      aria-hidden="true"
    />
    stale
  </span>
</template>

<style scoped>
.stale-marker {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  font-family: var(--font-cond);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps);
  text-transform: uppercase;
  border-radius: var(--radius-full);
  padding: var(--space-0-5) var(--space-2) var(--space-0-5) var(--space-1-5);
  background: var(--stale-bg, var(--warn-bg));
  border: 1px solid var(--stale-border, var(--warn-border));
  color: var(--stale, var(--warn));
}
</style>
