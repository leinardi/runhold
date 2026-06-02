<script setup lang="ts">
import { computed } from 'vue'
import { Clock } from '@lucide/vue'

const props = defineProps<{
  lastSeenAt: string | null | undefined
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
  if (!props.lastSeenAt) return false
  return Date.now() - new Date(props.lastSeenAt).getTime() > 5 * 60_000
})

const label = computed(() => {
  if (!props.lastSeenAt) return ''
  return `Last seen ${formatRelative(props.lastSeenAt)}`
})
</script>

<template>
  <span
    v-if="isStale"
    class="stale-marker"
    :title="label"
    :aria-label="label"
  >
    <Clock
      :size="12"
      :stroke-width="2"
      aria-hidden="true"
    />
    {{ label }}
  </span>
</template>

<style scoped>
.stale-marker {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: var(--text-xs);
  font-weight: 500;
  border-radius: var(--radius-full);
  padding: 2px 7px 2px 5px;
  background: var(--stale-bg, var(--warn-bg));
  border: 1px solid var(--stale-border, var(--warn-border));
  color: var(--stale, var(--warn));
}
</style>
